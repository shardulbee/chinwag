"""Apply our small lifecycle overlay to the pinned mlx-lm venv, idempotently."""
import hashlib
import importlib.util
from pathlib import Path
import subprocess

ORIGINAL = '19d29e132cdf8f09c7e4b1676e01cb2fb71b61f0d1d6a53de8158b3ae27931ef'
PATCHED = '784e5ed6529815c950b9019039155f81b37de01df46ba4d96fef505d748163f3'

if __name__ == '__main__':
    package = Path(importlib.util.find_spec('mlx_lm').origin).parent
    source = package / 'server.py'
    digest = hashlib.sha256(source.read_bytes()).hexdigest()
    if digest == ORIGINAL:
        subprocess.run(['patch', '-p1', '-i', str(Path(__file__).parent.resolve() / 'patches/mlx-lm-idle.patch')], cwd=package.parent, check=True)
    elif digest != PATCHED:
        raise SystemExit('Unexpected mlx-lm server revision; refusing to patch')
    assert hashlib.sha256(source.read_bytes()).hexdigest() == PATCHED
    print('Pinned mlx-lm lifecycle overlay ready')
