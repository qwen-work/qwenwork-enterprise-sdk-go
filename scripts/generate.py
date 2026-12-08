"""Deterministic native SDK generation from the checked-in TS contract projection."""
import hashlib, json, keyword, re, sys, subprocess
from pathlib import Path
ROOT = Path(__file__).resolve().parents[1]
LANG = 'go'
ops = json.loads((ROOT / 'openapi/operations.json').read_text())
models = json.loads((ROOT / 'openapi/normalized.json').read_text())
outputs = {}

def emit(path, text):
    text = text.rstrip() + '\n'
    if path.endswith('.go'):
        text = subprocess.run(['gofmt'], input=text, text=True, check=True, capture_output=True).stdout
    outputs[path] = text

def pas(s):
    return ''.join((x[:1].upper() + x[1:] for x in re.split('[^A-Za-z0-9]', s) if x))

def snake(s):
    s = re.sub('([a-z0-9])([A-Z])', '\\1_\\2', s).replace('-', '_')
    return s + '_' if keyword.iskeyword(s) else s

def safe(s):
    s = re.sub('[^A-Za-z0-9_]', '_', s)
    return s + '_' if s in {'class', 'default', 'package', 'import', 'new', 'return', 'type', 'interface', 'switch', 'enum', 'var', 'const', 'null', 'boolean', 'int', 'long', 'float', 'double', 'public', 'private', 'protected', 'final', 'static', 'void', 'native', 'assert', 'throw', 'throws', 'try', 'catch', 'finally', 'while', 'do', 'for', 'if', 'else', 'break', 'continue', 'this', 'super', 'extends', 'implements', 'instanceof', 'synchronized', 'volatile', 'transient', 'record', 'yield', 'getClass', 'wait', 'notify', 'notifyAll'} else s

def name(source, ref):
    return pas(source) + '_' + pas(ref.split('/')[-1])

def typ(s, source, lang):
    if not s:
        return {'python': 'Any', 'go': 'any', 'java': 'Object'}[lang]
    if '$ref' in s:
        return name(source, s['$ref']) if lang != 'java' else 'Models.' + name(source, s['$ref'])
    t = s.get('type')
    t = next((x for x in t if x != 'null'), 'null') if isinstance(t, list) else t
    if s.get('anyOf') or s.get('oneOf') or s.get('allOf'):
        return {'python': 'Any', 'go': 'any', 'java': 'Object'}[lang]
    if t == 'array':
        v = typ(s.get('items', {}), source, lang)
        return {'python': f'list[{v}]', 'go': f'[]{v}', 'java': f'java.util.List<{v}>'}[lang]
    return {'python': {'string': 'str', 'integer': 'int', 'number': 'float', 'boolean': 'bool', 'object': 'dict[str, Any]'}, 'go': {'string': 'string', 'integer': 'int64', 'number': 'float64', 'boolean': 'bool', 'object': 'map[string]any'}, 'java': {'string': 'String', 'integer': 'Long', 'number': 'Double', 'boolean': 'Boolean', 'object': 'java.util.Map<String,Object>'}}[lang].get(t, {'python': 'Any', 'go': 'any', 'java': 'Object'}[lang])

def operation_schema(o):
    m = models[o['source']]
    raw = m['paths'][o['path']][o['method'].lower()]
    body = next(iter(raw.get('requestBody', {}).get('content', {}).values()), {}).get('schema', {})
    response = next((r.get('content', {}).get('application/json', {}).get('schema', {}) for k, r in raw.get('responses', {}).items() if re.match('2[0-9][0-9]', k)), {})
    return (body, response, raw)
schemas = [(source, k, s) for source, m in models.items() for k, s in m.get('components', {}).get('schemas', {}).items()]
assert len({(o['plane'], o['resource']) for o in ops}) == len(ops)
assert len(ops) == len(json.loads((ROOT / 'openapi/selection.json').read_text()))
trees = {}
for plane in ['admin', 'app']:
    tree = {}
    for o in ops:
        if o['plane'] != plane:
            continue
        node = tree
        parts = o['resource'].split('.')
        for p in parts[:-1]:
            node = node.setdefault(p, {})
        node[parts[-1]] = o
    trees[plane] = tree

def nodes(tree, path):
    yield (path, tree)
    for k, v in tree.items():
        if 'operationId' not in v:
            yield from nodes(v, path + [k])
allnodes = [(plane, path, node) for plane, tree in trees.items() for path, node in nodes(tree, [plane])]
catalog = json.dumps({o['operationId']: o for o in ops}, ensure_ascii=False, separators=(',', ':'))
if LANG == 'python':
    lines = ['# Generated. Do not edit.', 'from __future__ import annotations', 'from typing import Any, TypedDict, NotRequired']
    for source, k, s in schemas:
        n = name(source, k)
        if s.get('type') == 'object' or 'properties' in s:
            props = []
            for key, v in s.get('properties', {}).items():
                t = typ(v, source, 'python')
                t = t + ' | None' if v.get('nullable') or (isinstance(v.get('type'), list) and 'null' in v['type']) else t
                props.append(repr(key) + ': ' + repr(t if key in s.get('required', []) else f'NotRequired[{t}]'))
            lines.append(n + ' = TypedDict(' + repr(n) + ', {' + ', '.join(props) + '})')
        else:
            lines.append(n + ' = Any')
    for o in ops:
        body, resp, raw = operation_schema(o)
        n = pas(o['plane']) + pas(o['resource'])
        t = typ(body, o['source'], 'python')
        if o['mode'] == 'body':
            lines.append(f'{n}Params = ' + (t if '[' not in t else 'Any'))
        else:
            lines.append(f'{n}Params = dict[str, Any]')
        lines.append(f'{n}Response = ' + typ(resp, o['source'], 'python'))
    emit('src/qwenwork_enterprise/models.py', '\n'.join(lines))
    lines = ['# Generated. Do not edit.', 'from __future__ import annotations', 'from typing import Any', 'from .core import Client, Resource, RequestOptions, Response, EventStream', 'from . import models']
    for plane, path, node in reversed(allnodes):
        cls = pas('.'.join(path)) + 'Resource'
        lines += [f'class {cls}(Resource):', '    def __init__(self, client: Client):', '        super().__init__(client)']
        for k, v in node.items():
            if 'operationId' not in v:
                lines.append(f"        self.{snake(k)} = {pas('.'.join(path + [k]))}Resource(client)")
        for k, o in node.items():
            if 'operationId' not in o:
                continue
            n = pas(plane) + pas(o['resource'])
            args = [snake(p) + ': str | int' for p in o['pathParams']]
            if o['mode'] != 'none':
                args.append(f'params: models.{n}Params | None = None')
            args += ['*, options: RequestOptions | None = None']
            pathmap = '{' + ', '.join((repr(p) + ': ' + snake(p) for p in o['pathParams'])) + '}'
            param = 'params' if o['mode'] != 'none' else 'None'
            ret = 'EventStream' if o['stream'] else f'Response[models.{n}Response]'
            lines += [f'    def {snake(k)}(self, ' + ', '.join(args) + f') -> {ret}:', f"        return self._client.request({o['operationId']!r}, {pathmap}, {param}, options)"]
            if o.get('pagination') and k == 'list':
                lines += [f'    def iterate(self, ' + ', '.join(args) + '):', f"        return self._client.iterate({o['operationId']!r}, {pathmap}, {param}, options)"]
    for plane in trees:
        cls = 'QwenWork' + pas(plane)
        cred = 'api_key: str' if plane == 'admin' else 'access_token: str | None = None, token_provider=None'
        auth = 'api_key' if plane == 'admin' else 'access_token'
        provider = 'None' if plane == 'admin' else 'token_provider'
        lines += [f'class {cls}({pas(plane)}Resource):', f'    def __init__(self, base_url: str, {cred}, **kwargs):', f'        super().__init__(Client(base_url, {auth}, plane={plane!r}, token_provider={provider}, **kwargs))', '    def close(self): self._client.close()', '    def __enter__(self): return self', '    def __exit__(self, *args): self.close()']
    emit('src/qwenwork_enterprise/api.py', '\n'.join(lines))
    emit('src/qwenwork_enterprise/operations.json', catalog)
elif LANG == 'go':
    lines = ['// Code generated by scripts/generate.py; DO NOT EDIT.', 'package qwenwork', 'import ("context"; "encoding/json")', 'var _ = json.Marshal']
    for source, k, s in schemas:
        n = name(source, k)
        if s.get('type') == 'object' or 'properties' in s:
            lines += [f'type {n} map[string]any']
            for key, v in s.get('properties', {}).items():
                t = typ(v, source, 'go')
                fn = pas(key)
                lines += [f'func (m {n}) With{fn}(v {t}) {n} {{ if m==nil {{m={n}{{}}}};m[{json.dumps(key)}]=v;return m }}']
        else:
            lines.append(f'type {n} = ' + typ({kk: vv for kk, vv in s.items() if kk != '$ref'}, source, 'go'))
    for plane, path, node in reversed(allnodes):
        cls = pas('.'.join(path)) + 'Resource'
        lines += [f'type {cls} struct {{ client *Client']
        for k, v in node.items():
            if 'operationId' not in v:
                lines.append(f"{pas(k)} *{pas('.'.join(path + [k]))}Resource")
        lines += ['}', f'func new{cls}(c *Client) *{cls} {{return &{cls}{{client:c,']
        for k, v in node.items():
            if 'operationId' not in v:
                lines.append(f"{pas(k)}:new{pas('.'.join(path + [k]))}Resource(c),")
        lines += ['}}']
        for k, o in node.items():
            if 'operationId' not in o:
                continue
            n = pas(plane) + pas(o['resource'])
            body, resp, raw = operation_schema(o)
            bt = typ(body, o['source'], 'go')
            rt = typ(resp, o['source'], 'go')
            lines += [f'type {n}Request struct {{ Input }}', f'func (r {n}Request) WithBody(v {bt}) {n}Request {{ r.Body=v;return r }}']
            for p in raw.get('parameters', []):
                if p.get('in') not in ['path', 'query', 'header']:
                    continue
                field = {'path': 'Path', 'query': 'Query', 'header': 'Headers'}[p['in']]
                pn = p['name']
                t = typ(p.get('schema', {}), o['source'], 'go')
                lines += [f'func (r {n}Request) With{pas(pn)}(v {t}) {n}Request {{ if r.{field}==nil{{r.{field}=map[string]any{{}}}};r.{field}[{json.dumps(pn)}]=v;return r }}']
            if o['stream']:
                lines += [f"func (r *{cls}) {pas(k)}(ctx context.Context, in {n}Request, opts ...RequestOption) (*EventStream,error) {{ return r.client.Stream(ctx,{json.dumps(o['operationId'])},in.Input,opts...) }}"]
            else:
                lines += [f"func (r *{cls}) {pas(k)}(ctx context.Context, in {n}Request, opts ...RequestOption) (*Response[{rt}],error) {{ return call[{rt}](ctx,r.client,{json.dumps(o['operationId'])},in.Input,opts...) }}"]
            if o.get('pagination') and k == 'list':
                lines += [f"func (r *{cls}) Iterate(ctx context.Context,in {n}Request,yield func(any) bool,opts ...RequestOption) error {{return r.client.Iterate(ctx,{json.dumps(o['operationId'])},in.Input,yield,opts...)}}"]
    emit('api_generated.go', '\n'.join(lines))
    emit('operations.json', catalog)
else:
    pre = 'src/main/java/com/qwenwork/enterprise/'
    lines = ['package com.qwenwork.enterprise;', 'import java.util.*;', 'public final class Models { private Models() {}']
    for source, k, s in schemas:
        n = name(source, k)
        if s.get('type') == 'object' or 'properties' in s:
            lines += [f'public static class {n} extends LinkedHashMap<String,Object> {{']
            for key, v in s.get('properties', {}).items():
                t = typ(v, source, 'java')
                lines.append(f'public {n} with{pas(key)}({t} value) {{ put({json.dumps(key)},value);return this; }}')
            lines += ['}']
        else:
            lines += [f'public static class {n} extends LinkedHashMap<String,Object> {{}}']
    lines += ['}']
    emit(pre + 'Models.java', '\n'.join(lines))
    for plane, path, node in allnodes:
        cls = pas('.'.join(path)) + 'Resource'
        lines = ['package com.qwenwork.enterprise;', 'import java.io.*;', 'import java.util.*;', f'public class {cls} {{', 'protected final Client client;', f'public {cls}(Client client) {{this.client=client;}}']
        for k, v in node.items():
            if 'operationId' not in v:
                lines.append(f"public {pas('.'.join(path + [k]))}Resource {safe(k)}() {{ return new {pas('.'.join(path + [k]))}Resource(client); }}")
        for k, o in node.items():
            if 'operationId' not in o:
                continue
            n = pas(plane) + pas(o['resource'])
            body, resp, raw = operation_schema(o)
            bt = typ(body, o['source'], 'java')
            lines += [f'public static class {n}Request extends Request {{', f'public {n}Request body({bt} value) {{this.body=value;return this;}}']
            for p in raw.get('parameters', []):
                if p.get('in') not in ['path', 'query', 'header']:
                    continue
                field = {'path': 'path', 'query': 'query', 'header': 'headers'}[p['in']]
                pn = p['name']
                t = typ(p.get('schema', {}), o['source'], 'java')
                lines.append(f'public {n}Request with{pas(pn)}({t} value) {{ {field}.put({json.dumps(pn)}, value);return this; }}')
            lines += ['}']
            rt = 'EventStream' if o['stream'] else 'Response'
            method = 'stream' if o['stream'] else 'request'
            lines += [f"public {rt} {safe(k)}({n}Request request, RequestOptions options) throws IOException,InterruptedException {{return client.{method}({json.dumps(o['operationId'])},request,options);}}", f'public {rt} {safe(k)}({n}Request request) throws IOException,InterruptedException {{return {safe(k)}(request,new RequestOptions());}}']
            if o.get('pagination') and k == 'list':
                lines.append(f"public void iterate({n}Request request, RequestOptions options, java.util.function.Predicate<Object> consumer) throws IOException,InterruptedException {{client.iterate({json.dumps(o['operationId'])},request,options,consumer);}}")
        lines += ['}']
        emit(pre + cls + '.java', '\n'.join(lines))
    emit('src/main/resources/operations.json', catalog)
emit('docs/operations.md', '# Public operation inventory\n\n| Plane | Resource | Method | Path |\n|---|---|---|---|\n' + '\n'.join((f"| {o['plane']} | {o['resource']} | {o['method']} | `{o['path']}` |" for o in ops)))
check = '--check' in sys.argv
bad = []
for path, content in outputs.items():
    p = ROOT / path
    if check:
        if not p.exists() or p.read_text() != content:
            bad.append(path)
    else:
        p.parent.mkdir(parents=True, exist_ok=True)
        p.write_text(content)
if bad:
    raise SystemExit('Generated drift: ' + ', '.join(bad))
print(f'{LANG}: {len(ops)} operations; {len(schemas)} schema definitions; {len(outputs)} generated files verified' if check else f'{LANG}: generated {len(outputs)} files')
