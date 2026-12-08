"""Verify native distributions using isolated consumer directories."""
import hashlib
import json
import os
import shutil
import subprocess
import sys
import tempfile
import zipfile
from pathlib import Path

lang = 'go'
root = Path(__file__).resolve().parents[1]
work = Path(tempfile.mkdtemp(prefix='qwe-consumer-'))
def run(*args, cwd=work, env=None):
    subprocess.run([str(x) for x in args], cwd=cwd, env=env, check=True)

if lang == 'python':
    dist = root / 'dist'
    run(sys.executable, root / 'build_backend.py', dist)
    wheel = next(dist.glob('*.whl'))
    with zipfile.ZipFile(wheel) as archive:
        assert not any('.env' in n or '__pycache__' in n for n in archive.namelist())
        operations = json.loads(archive.read('qwenwork_enterprise/operations.json'))
        assert len(operations) == 341
    target = work / 'site'
    run(sys.executable, '-m', 'pip', 'install', '--no-cache-dir', '--no-index', '--no-deps', '--target', target, wheel)
    shutil.copyfile(root / 'examples/basic.py', work / 'basic.py')
    env = dict(os.environ, PYTHONPATH=str(target))
    run(sys.executable, 'basic.py', '--offline', env=env)
    run(sys.executable, '-c', 'import qwenwork_enterprise as q; assert q.__version__ == "0.1.0"; assert q.AsyncQwenWorkApp; assert q.models', env=env)
    rebuilt = work / 'rebuilt'
    run(sys.executable, '-m', 'pip', 'wheel', '--no-cache-dir', '--no-index', '--no-deps', '--no-build-isolation', '--wheel-dir', rebuilt, next(dist.glob('*.tar.gz')))
    assert hashlib.sha256(wheel.read_bytes()).digest() == hashlib.sha256(next(rebuilt.glob('*.whl')).read_bytes()).digest()
    print('PASS: installed wheel, isolated consumer, sdist rebuild, identical wheel SHA-256')
elif lang == 'go':
    sdk = work / 'sdk'
    sdk.mkdir()
    for path in list(root.glob('*.go')) + [root / 'go.mod', root / 'operations.json']:
        if not path.name.endswith('_test.go'): shutil.copyfile(path, sdk / path.name)
    consumer = work / 'consumer'
    consumer.mkdir()
    module = (root / 'go.mod').read_text().splitlines()[0].split()[1]
    (consumer / 'go.mod').write_text(f'module example.com/sdk-consumer\n\ngo 1.22\n\nrequire {module} v0.1.0\nreplace {module} => {sdk}\n')
    shutil.copyfile(root / 'examples/basic/main.go', consumer / 'main.go')
    run('go', 'run', '-mod=mod', '.', '-offline', cwd=consumer)
    print('PASS: independent Go consumer with copied SDK and no sibling checkout dependency')
else:
    artifact = root / 'target/qwenwork-enterprise-0.1.0.jar'
    jars = [artifact]
    cache = Path.home() / '.m2/repository/com/fasterxml/jackson/core'
    for name in ['jackson-databind', 'jackson-core', 'jackson-annotations']:
        jars.append(cache / name / '2.17.2' / (name + '-2.17.2.jar'))
    copied = []
    for jar in jars:
        assert jar.exists(), jar
        target = work / jar.name
        shutil.copyfile(jar, target)
        copied.append(str(target))
    shutil.copyfile(root / 'examples/Example.java', work / 'Example.java')
    cp = os.pathsep.join(copied)
    run('javac', '--release', '17', '-cp', cp, 'Example.java')
    run('java', '-cp', cp + os.pathsep + str(work), 'Example', '--offline')
    with zipfile.ZipFile(artifact) as jar:
        assert len(json.loads(jar.read('operations.json'))) == 341
    print('PASS: independent Java consumer compiled against packaged JAR and Jackson only')
print(json.dumps({'language': lang, 'consumerDirectory': str(work), 'status': 'PASS'}))
