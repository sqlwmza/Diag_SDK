"""Diag 在线与独立包共用的槽位执行器。每个工程使用独立的模块与对象空间。"""
import base64
import contextlib
import hashlib
import importlib
import inspect
import io
import json
import pathlib
import pickle
import sys
import time
import types
import subprocess
import math
import re

ROOT = pathlib.Path.cwd()
worker = sys.argv[-1] == '--worker'
request = json.load(sys.stdin.buffer) if worker else json.loads((ROOT/'visit.json').read_bytes())
shelf = ROOT/'objects.bin'
destination = ROOT/'after.bin'
sdk = types.ModuleType('node_sdk')


def save_file(data, *args, **kwargs):
    if not isinstance(data, bytes):
        raise TypeError('附件必须为字节流')
    name = hashlib.sha256(data).hexdigest()
    (ROOT/'files').mkdir(exist_ok=True)
    (ROOT/'files'/name).write_bytes(data)
    return name


sdk.save_file = save_file
sys.modules['node_sdk'] = sdk


def bind(call):
    module = importlib.import_module(call['module'])
    fn = module
    for part in call['interface'].split('.'):
        if not part.isidentifier() or part.startswith('_'):
            raise ValueError('接口名称不合法')
        fn = getattr(fn, part)
    if not callable(fn) or inspect.iscoroutinefunction(fn) or inspect.isasyncgenfunction(fn):
        raise ValueError('接口必须是同步函数')
    return fn


def probe():
    signatures = {}
    defaults = {}
    required = set()
    for item in request['calls']:
        call = item['call']
        path = item['node'] + ' · ' + item['slot']
        fn = bind(call)
        sig = inspect.signature(fn)
        params = list(sig.parameters.values())
        if item['slot'] != 'constructs' and call.get('object') and params:
            sig = sig.replace(parameters=params[1:])
        if any(p.kind in (p.POSITIONAL_ONLY, p.VAR_POSITIONAL, p.VAR_KEYWORD) for p in sig.parameters.values()):
            raise ValueError(path + ' 只支持显式关键字形参')
        if item['slot']=='constructs' and inspect.isclass(fn):
            for use in request['calls']:
                candidate = use['call']
                if (use['slot']!='constructs' and candidate.get('object')==call['object']
                        and not candidate['interface'].startswith(call['interface']+'.')):
                    raise ValueError('构造器与实例方法类型不匹配')
        if item['slot'] != 'constructs' and not call.get('object') and '.' in call['interface']:
            owner, member = call['interface'].split('.', 1)
            descriptor = inspect.getattr_static(getattr(importlib.import_module(call['module']), owner), member)
            if not isinstance(descriptor, (staticmethod, classmethod)):
                raise ValueError(path+' 实例方法须绑定已构造对象')
        args = call.get('arguments') or {}
        if call.get('_contract'):
            contract = call['_contract']
            if (item['slot']=='constructs') != (contract['kind']=='constructor'):
                raise ValueError('构造槽与接口类型不匹配')
            ports = {p['key']:p for p in contract['publicInputs'] or []}
            if args.keys()-ports.keys():
                raise ValueError(path+' 未声明的公开参数')
            for k,p in ports.items():
                arg = args.get(k, {})
                if arg.get('source') == 'input':
                    if 'value' in p:
                        defaults.setdefault(arg['name'], p['value'])
                    elif p['schema'].get('required'):
                        required.add(arg['name'])
                if k not in args and 'value' not in p and p['schema'].get('required'):
                    raise ValueError(path+' 缺少公开参数 '+k)
            args = {k:None for k,v in (contract['inputMap'] or {}).items() if v['kind']!='omit'}
            args.update({p['key']:None for p in contract['inputs'] or [] if 'value' in p})
        try:
            sig.bind(**args)
        except TypeError as e:
            raise ValueError(path + ' ' + str(e)) from None
        for k, arg in args.items():
            if not isinstance(arg, dict) or arg.get('source') != 'input':
                continue
            default = sig.parameters[k].default
            name = arg['name']
            if default == inspect.Parameter.empty:
                required.add(name)
            elif default is None or isinstance(default, (bool, float, int, str, list, dict)):
                defaults.setdefault(name, default)
        signatures[call['project']+'.'+call['module']+'.'+call['interface']] = str(sig)
    return {'signature': hashlib.sha256(json.dumps(signatures, sort_keys=True).encode()).hexdigest(),
            'defaults': defaults, 'required': sorted(required)}


def mapped(data, ports, mapping, defaults):
    out = {}
    for p in ports or []:
        key = p['key']
        m = (mapping or {}).get(key, {'kind':'omit'})
        if m['kind']=='omit':
            if defaults and 'value' in p:
                out[key] = p['value']
            elif p['schema'].get('required'):
                raise ValueError('缺少端口 '+key)
            continue
        if m['kind']=='source':
            item = data
            for part in m['path'].split('.'):
                item = item[part]
            out[key] = item
        elif m['kind']=='literal':
            out[key] = m['value']
        else:
            raise ValueError('不支持的映射类型')
    return checked(out, ports)


def checked(data, ports, defaults=False):
    def check(x, schema):
        kind = schema['type']
        if kind=='number':
            good = (type(x) in (float,int) and math.isfinite(x)
                    and schema.get('min', x)<=x<=schema.get('max', x))
            if good and 'precision' in schema:
                good = abs(x-round(x,schema['precision']))<1e-9
        elif kind=='judgment':
            good = type(x) is bool
        elif kind=='collection':
            good = isinstance(x,list)
            if good:
                for v in x:
                    check(v,schema['item'])
        elif kind=='data-group':
            good = isinstance(x,dict)
            if good:
                checked(x,[dict(v,key=k) for k,v in schema['members'].items()])
        else:
            good = isinstance(x,str) and (bool(x.strip()) or not (schema.get('required') or kind=='file-resource'))
            if kind=='options':
                good = x in [op['value'] for op in schema['options']]
        if not good:
            raise ValueError('端口契约不符 '+kind)

    out = dict(data)
    if out.keys()-{p['key'] for p in ports or []}:
        raise ValueError('存在未声明端口')
    for p in ports or []:
        k = p['key']
        if k not in out and defaults and 'value' in p:
            out[k] = p['value']
        if k in out:
            check(out[k],p['schema'])
        elif p['schema'].get('required'):
            raise ValueError('缺少必填端口 '+k)
    return out


def execute():
    snapshot = base64.b64decode(request.get('state','')) if worker else (shelf.read_bytes() if shelf.exists() else b'')
    objects, cache = pickle.loads(snapshot) if snapshot else ({},{})
    for key, data in (request.get('retained') or {}).items():
        cache.setdefault(key, base64.b64decode(data))
    slots = request.get('slots') or {}
    report = {'calls': []}
    previous, shown = request.get('previous'), request.get('shown')

    def value(spec):
        if 'lit' in spec:
            return spec['lit']
        if 'items' in spec:
            return [value(i) for i in spec['items']]
        if 'fields' in spec:
            return {k: value(v) for k,v in spec['fields'].items()}
        src = spec['source']
        if src == 'previous':
            result = previous
        elif src == 'presentation':
            result = shown
        else:
            result = request[src][spec['name']]
        for part in spec.get('path', '').split('.'):
            if part:
                result = result[int(part)] if isinstance(result, (list,tuple)) else result[part]
        if (src in ('input', 'parameter') and spec.get('file', True)
                and isinstance(result, dict) and 'hash' in result):
            key = str(result['hash'])
            if len(key) != 64 or any(ch not in '0123456789abcdef' for ch in key):
                raise ValueError('上传文件引用无效')
            path = ROOT / 'uploads' / key
            if not path.is_file():
                raise ValueError('缺少上传文件')
            return str(path)
        return result

    def invoke(call, slot):
        started = time.perf_counter()
        kwargs = {key: value(v) for key,v in (call.get('arguments') or {}).items()}
        argument_types = {key:type(v).__name__ for key,v in kwargs.items()}
        spec = call.get('_contract')
        if spec:
            kwargs = mapped(checked(kwargs, spec['publicInputs'], True),spec['inputs'],spec['inputMap'],True)
        name = call.get('object')
        cache_key = hashlib.sha256(pickle.dumps((name,call['project'],call['module'],call['interface'],call.get('_version'),sorted(kwargs.items())))).hexdigest()
        cached = slot == 'fetch' and call.get('useCache', True) and cache_key in cache
        if cached:
            result = pickle.loads(cache[cache_key])
        else:
            if slot != 'constructs' and name:
                cls = getattr(importlib.import_module(call['module']),call['interface'].split('.')[0])
                if type(objects[name]) is not cls:
                    raise ValueError('构造结果与已授权方法类型不符')
            fn = (getattr(objects[name],call['interface'].split('.')[-1])
                  if slot != 'constructs' and name else bind(call))
            result = fn(**kwargs)
            if spec and slot!='constructs':
                if not isinstance(result,dict) and len(spec['outputs'] or [])==1:
                    result = {spec['outputs'][0]['key']:result}
                result = mapped(checked(result,spec['outputs']),spec['publicOutputs'],spec['outputMap'],False)
                if len(result)==1 and 'result' not in result:
                    result = next(iter(result.values()))
            if slot == 'fetch' and call.get('useCache', True):
                cache[cache_key] = pickle.dumps(result)
        report['calls'].append({'slot':slot, 'project':call['project'], 'interface':call['interface'],
                                'arguments':argument_types, 'cached':cached,
                                'durationMs':round((time.perf_counter()-started)*1000, 2)})
        return result

    for call in slots.get('constructs') or []:
        objects[call['object']] = invoke(call,'constructs')
    if slots.get('test'):
        report['test'] = invoke(slots['test'],'test')
    for name in ['fetch','process']:
        if slots.get(name):
            previous = invoke(slots[name],name)
    projection = (slots.get('process') or {}).get('projection')
    if projection:
        def project(spec):
            if 'lit' in spec:
                return spec['lit']
            if 'items' in spec:
                return [project(x) for x in spec['items']]
            if 'fields' in spec:
                return {key:project(x) for key,x in spec['fields'].items()}
            if spec.get('source')!='value' or spec['name']!=projection['id']:
                raise ValueError('仅支持本次调用结果')
            result = previous
            for key in spec.get('path','').split('.'):
                if key:
                    result = result[key]
            return result
        views = [{'type':item['type'],'value':project(item['value'])} for item in projection['presentation']]
        if views:
            report.update(views=views,view=views[0])
        decision = projection['decision']
        yes = project(decision['result'])
        if type(yes) is not bool:
            raise ValueError('判定结果必须为布尔值')
        report.update(result='yes' if yes else 'no',reason=str(project(decision['reason'])))
    if slots.get('present'):
        call = slots['present']
        shown = invoke(call,'present')
        kind = call['view']
        if kind == 'image':
            def image(item):
                if isinstance(item,dict) and not call.get('_contract'):
                    item = item.get('image')
                if isinstance(item,bytes):
                    item = save_file(item)
                if not isinstance(item,str) or not re.fullmatch('[0-9a-f]{64}',item):
                    raise ValueError('图片展示需要文件摘要或字节流')
                return item
            if isinstance(shown,dict) and 'images' in shown:
                shown = shown.get('images')
            if isinstance(shown,list):
                if not shown:
                    raise ValueError('图片列表为空')
                shown = [image(x) for x in shown]
            else:
                shown = image(shown)
        if kind == 'metrics' and not isinstance(shown,(list,dict)):
            raise ValueError('指标必须为列表或字典')
        if kind == 'line' and not isinstance(shown,(list,dict)):
            raise ValueError('曲线必须为列表或序列对象')
        if kind == 'table' and not isinstance(shown,(list,dict)):
            raise ValueError('表格必须含行数据')
        report['view'] = {'type':kind,'value':shown}
    call = slots.get('decide')
    if call and not call.get('human'):
        verdict = invoke(call,'decide')
        if isinstance(verdict,dict):
            report['reason'] = str(verdict.get('reason',''))
            # Legacy managed decisions can expose a single named judgment alongside e.g. reason.
            judgments = [p['key'] for p in ((call.get('_contract') or {}).get('publicOutputs') or [])
                         if p['schema']['type'] == 'judgment']
            key = judgments[0] if len(judgments) == 1 and 'result' not in verdict else 'result'
            verdict = verdict.get(key)
        if type(verdict) is bool:
            verdict = 'yes' if verdict else 'no'
        elif isinstance(verdict,str) and not call.get('_contract'):
            verdict = verdict.strip().lower()
        if verdict not in ('yes','no'):
            raise ValueError('判断结果必须为布尔值、yes 或 no')
        report['result'] = verdict
    report['_retained'] = {k: base64.b64encode(v).decode('ascii') for k, v in cache.items()}
    frozen = pickle.dumps((objects,cache))
    if worker:
        report['_state'] = base64.b64encode(frozen).decode()
        if request.get('carry'):
            report['_carry'] = [previous,shown]
    else:
        destination.write_bytes(frozen)
    return report


def orchestrate():
    targets = request['targets']
    probing = request['action']=='probe'
    groups = []
    if probing:
        for item in request['calls']:
            project = item['call']['project']
            if not groups or groups[-1][0]!=project:
                groups.append((project,[]))
            groups[-1][1].append(item)
    else:
        slots = request['slots']
        for slot in ('constructs','fetch','process','present','decide','test'):
            for call in ((slots.get(slot) or []) if slot=='constructs' else [slots.get(slot)]):
                if not call or call.get('human'):
                    continue
                project = call['project']
                if not groups or groups[-1][0]!=project:
                    groups.append((project,{}))
                chunk = groups[-1][1]
                if slot=='constructs':
                    chunk.setdefault(slot,[]).append(call)
                else:
                    chunk[slot] = call

    states = json.loads(shelf.read_bytes()) if shelf.exists() else {}
    out = {'calls':[],'_retained':{}}
    signatures, defaults, required = [], {}, set()
    previous, shown = None, None
    for i,(project,group) in enumerate(groups):
        target = targets[project]
        part = dict(action=request['action'], folder=target['folder'], state=states.get(project,''),
                    input=request.get('input'), parameter=request.get('parameter'),
                    previous=previous, shown=shown, carry=i+1<len(groups), retained=request.get('retained'))
        part['calls' if probing else 'slots'] = group
        proc = subprocess.run([target.get('python') or sys.executable,'-I','-B',str(pathlib.Path(__file__).resolve()),'--worker'],
                              input=json.dumps(part).encode(),capture_output=True,timeout=100,check=True)
        response = json.loads(proc.stdout)
        if response.get('error'):
            return response
        if probing:
            signatures.append(response['signature'])
            defaults.update(response['defaults'])
            required.update(response['required'])
            continue
        states[project] = response.pop('_state')
        previous, shown = response.pop('_carry',[None,None])
        out['calls'].extend(response.pop('calls'))
        out['_retained'].update(response.pop('_retained'))
        out.update(response)
    if probing:
        digest = signatures[0] if len(signatures)==1 else hashlib.sha256(json.dumps(signatures).encode()).hexdigest()
        return dict(signature=digest,defaults=defaults,required=sorted(required))
    destination.write_text(json.dumps(states),encoding='utf8')
    return out


try:
    with contextlib.redirect_stdout(io.StringIO()):
        if worker:
            sys.path.insert(0,str(ROOT/request['folder']))
        if request.get('targets'):
            answer = orchestrate()
        else:
            answer = probe() if request['action']=='probe' else execute()
    print(json.dumps(answer,ensure_ascii=True,allow_nan=False))
except Exception as exc:
    print(json.dumps({'error':type(exc).__name__+' '+str(exc)[:350]},ensure_ascii=True))
