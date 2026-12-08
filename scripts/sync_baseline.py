"""Import an explicitly pinned TypeScript SDK baseline; never read credentials."""
import argparse, hashlib, json, subprocess
from pathlib import Path
ROOT = Path(__file__).resolve().parents[1]
parser = argparse.ArgumentParser()
parser.add_argument('--source', required=True, type=Path)
parser.add_argument('--commit', required=True)
parser.add_argument('--apply', action='store_true', help='write reviewed contract snapshots')
args = parser.parse_args()
source = args.source.resolve()
commit = subprocess.check_output(['git', 'rev-parse', 'HEAD'], cwd=source, text=True).strip()
if args.commit != commit or len(args.commit) != 40:
    raise SystemExit('Source HEAD must equal the full requested commit')
dirty = subprocess.check_output(['git', 'status', '--porcelain', '--', 'openapi', 'src/generated', 'scripts/generate.mjs', 'scripts/normalize-openapi.mjs'], cwd=source, text=True)
if dirty:
    raise SystemExit('Source contract/generator checkout must be clean')
script = "import {readFile} from 'node:fs/promises';\nimport {normalizePublicModel} from './scripts/normalize-openapi.mjs';\nconst mapping=JSON.parse(await readFile('openapi/resources.json','utf8'));const ops=[];\nfor(const plane of ['admin','app']){\nconst text=await readFile(`src/generated/${plane}-resources.ts`,'utf8');\nfor(const m of text.matchAll(/bindOperation\\(core, (\\{[^\\n]+?\\}), \\w+Ops\\./g)){const d=JSON.parse(m[1]);ops.push({...mapping.find(x=>x.operationId===d.operationId),...d});}}\nconst manifest=JSON.parse(await readFile('openapi/manifest.json','utf8'));const models={};\nfor(const i of manifest.inputs)models[i.id]=normalizePublicModel(JSON.parse(await readFile(i.snapshot,'utf8')),i.id);\nconsole.log(JSON.stringify({ops,models}));"
data = json.loads(subprocess.check_output(['node', '--input-type=module', '-e', script], cwd=source, text=True))
manifest = json.loads((source / 'openapi/manifest.json').read_text())
selection = json.loads((source / 'openapi/selection.json').read_text())
if len(data['ops']) != len(selection) or len({o['operationId'] for o in data['ops']}) != len(selection):
    raise SystemExit('Operation projection coverage mismatch')
files = {str(p.relative_to(source)): p.read_bytes() for p in (source / 'openapi').glob('*.json')}
for key, value in [('operations', data['ops']), ('normalized', data['models'])]:
    files['openapi/' + key + '.json'] = (json.dumps(value, ensure_ascii=False, indent=2) + '\n').encode()
baseline = {'typescriptCommit': commit, 'contractCommit': manifest['sourceCommit'], 'operations': len(selection), 'sha256': {path: hashlib.sha256(content).hexdigest() for path, content in files.items()}}
files['openapi/baseline.json'] = (json.dumps(baseline, indent=2) + '\n').encode()
changed = [path for path, b in files.items() if not (ROOT / path).exists() or (ROOT / path).read_bytes() != b]
print(json.dumps({'typescriptCommit': commit, 'operations': len(selection), 'changedFiles': changed, 'applied': args.apply}, indent=2))
if args.apply:
    for path, content in files.items():
        (ROOT / path).write_bytes(content)
    print('Run scripts/generate.py and review all contract fixtures and generated diffs.')
