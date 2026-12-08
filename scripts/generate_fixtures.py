import json,re,sys
from pathlib import Path
root=Path(__file__).resolve().parents[1];models=json.loads((root/'openapi/normalized.json').read_text());ops=json.loads((root/'openapi/operations.json').read_text())
def sample(s,m,depth=0):
    if depth>5:return None
    if '$ref' in s:return sample(m['components']['schemas'][s['$ref'].split('/')[-1]],m,depth+1)
    if s.get('enum'):return next((v for v in s['enum'] if v is not None),None)
    if s.get('oneOf') or s.get('anyOf'):return sample((s.get('oneOf') or s.get('anyOf'))[0],m,depth+1)
    t=s.get('type');t=next((t for t in t if t!='null'),None) if isinstance(t,list) else t
    if t=='integer':return max(1,s.get('minimum',1))
    if t=='number':return 1.5
    if t=='boolean':return True
    if t=='array':return []
    if t=='object' or 'properties' in s:return {}
    return 'test'
cases=[]
for op in ops:
    m=models[op['source']];item=m['paths'][op['path']];raw=item[op['method'].lower()];path={};query={};headers={}
    for p in item.get('parameters',[])+raw.get('parameters',[]):
        key=p.get('name');kind=p.get('in')
        if kind=='path':path[key]='a/b ?'
        elif kind=='query' and p.get('required'):query[key]=sample(p.get('schema',{}),m)
        elif kind=='header' and p.get('required') and key.lower() not in {'idempotency-key','last-event-id','origin','x-qwenwork-csrf'} and key.lower() not in op.get('defaultHeaders',{}):headers[key]=sample(p.get('schema',{}),m)
    bodies=raw.get('requestBody',{}).get('content',{});body={} if bodies else None
    status=next((int(s) for s in raw['responses'] if re.fullmatch('2[0-9][0-9]',s)),200)
    schema=raw['responses'].get(str(status),{}).get('content',{}).get('application/json',{}).get('schema',{})
    response=sample(schema,m) if schema else {}
    cases.append(dict(id=op['operationId'],plane=op['plane'],resource=op['resource'],method=op['method'],route=op['path'],path=path,query=query,headers=headers,body=body,response=response,status=status,stream=op['stream'],managed=op.get('streamProtocol')=='managed',idempotency=op['idempotency'],mode=op['mode'],media=op['media']))
text=json.dumps(cases,ensure_ascii=False,indent=2)+'\n'
target=root/'tests/cases.json'
if '--check' in sys.argv:
    if not target.exists() or target.read_text()!=text:raise SystemExit('Fixture drift: regenerate and review tests/cases.json')
else:target.write_text(text)
print(f'{len(cases)} operation wire fixtures verified' if '--check' in sys.argv else f'Generated {len(cases)} wire fixtures')
