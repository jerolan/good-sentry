"""Add synthetic hours to the isolated reference fixture before handover."""
from datetime import datetime
from pathlib import Path

import sys

import duckdb

archive = Path("/code/uploads/goodsentry-archive/cold_storage/performance_spans")
first, second = sorted(archive.glob("org_*/????????"))
original, = first.glob("??/chunk_*.parquet")
db = duckdb.connect(config={"threads": 1})
org, project = db.execute(
    "SELECT DISTINCT organization_id, project_id FROM read_parquet(?)", [str(original)]
).fetchone()
hours = [h for h in range(24) if not (first / f"{h:02}").exists()]
if sys.argv[1:] == ["one-hour"]:
    hours = [int(original.parent.name)] * 2
for index, hour in enumerate(hours[:2]):
    stamp = datetime.strptime(first.name, "%Y%m%d").replace(hour=hour)
    folder = first if sys.argv[1:] == ["mixed"] else first / f"{hour:02}"
    folder.mkdir(exist_ok=True)
    target = folder / f"chunk_fixture_{index}.parquet"
    assert not target.exists()
    db.execute("""
        COPY (SELECT $org::INTEGER AS organization_id, $project::INTEGER AS project_id,
            'checkout' AS transaction_name, printf('%016x', i) AS span_id,
            printf('%032x', i) AS transaction_id, 'cache.get' AS op,
            'fixture cache.get' AS description, 8::DOUBLE AS duration,
            $stamp::TIMESTAMP AS timestamp
            FROM range($lo, $hi) AS sample(i))
        TO $target (FORMAT PARQUET, COMPRESSION ZSTD)
        """, dict(org=org, project=project, stamp=stamp, lo=index * 50000 + 1,
                  hi=(index + 1) * 50000 + 1, target=str(target)))
    print("Synthetic hour", stamp, "50000 spans")
