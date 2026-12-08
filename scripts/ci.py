"""Local and CI verification entrypoint. Never accesses enterprise credentials."""
import os
import subprocess
import sys
from pathlib import Path
ROOT = Path(__file__).resolve().parents[1]
LANG = "go"
def run(*args):
    subprocess.run(args, cwd=ROOT, check=True)
run(sys.executable, "scripts/generate.py", "--check")
run(sys.executable, "scripts/generate_fixtures.py", "--check")
if LANG == "python":
    run(sys.executable, "-m", "unittest", "discover", "-s", "tests", "-v")
else:
    run(sys.executable, "-m", "unittest", "discover", "-s", "tests", "-p", "test_contract.py")
    if LANG == "go":
        run("go", "test", "-race", "./...")
        run("go", "vet", "./...")
        run("go", "build", "./...")
    else:
        run("mvn", "-B", "-ntp", "test", "package")

run(sys.executable, "scripts/verify_package.py")
