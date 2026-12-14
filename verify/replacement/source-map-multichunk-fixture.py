from argparse import ArgumentParser
from base64 import b64encode
from pathlib import Path
from random import Random
import os
import subprocess

parser = ArgumentParser(description="Build a reproducible ordinary JS bundle for the local replacement fixture.")
parser.add_argument("directory", type=Path)
parser.add_argument("variant", choices=("reference", "candidate"))
parser.add_argument("esbuild")
parser.add_argument("cli")
args = parser.parse_args()
work = args.directory / "browser"
src = work / "src"
src.mkdir(parents=True, exist_ok=True)
message = "local browser source map" if args.variant == "reference" else "fresh browser source map"
(src / "original.ts").write_text(f"""function sourceMapFailure(): never {{
  const marker = "{message}";

  throw new Error(marker);
}}
Object.assign(globalThis, {{ sourceMapFailure }});
""", encoding="utf-8")
rng = Random(2738 if args.variant == "reference" else 2739)
count = 6 if args.variant == "reference" or os.environ.get("GOODSENTRY_TEST_LARGE_BUNDLE") == "1" else 1
asset = "asset" if args.variant == "reference" else "companion"
for index in range(count):
    data = b64encode(rng.randbytes((23 * (1 << 20)) // 4)).decode("ascii")
    (src / f"{asset}-{index}.js").write_text(f'export default "{data}";\n', encoding="utf-8")
env = {**os.environ, "GOMAXPROCS": "2", "SENTRY_DISABLE_UPDATE_CHECK": "1"}
subprocess.run([args.esbuild, "src/original.ts", "--bundle", "--minify", "--sourcemap",
                "--outfile=dist/app.min.js"], check=True, cwd=work, env=env)
subprocess.run([args.esbuild, *[f"src/{asset}-{index}.js" for index in range(count)],
                "--minify", "--sourcemap", "--sources-content=false", "--outdir=dist"],
               check=True, cwd=work, env=env)
subprocess.run([args.cli, "sourcemaps", "inject", "dist"], check=True, cwd=work, env=env, timeout=70)
