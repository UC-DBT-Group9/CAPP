# CAPP: Cost-Aware Pushdown Planner

CAPP is a query planner for disaggregated cloud databases, where data lives in
storage and queries run on separate compute. For each query it decides whether
to **push the filter and projection down to storage** (like Amazon S3 Select) or
**pull the raw data** to compute and filter there, picking whichever has the
lower estimated dollar cost.

Since S3 Select is no longer available to new AWS customers, the repository
includes a small simulator: a coordinator plus storage workers that hold CSV
tables and can run filters locally, communicating over Go's `net/rpc`.

Course project for CS 5151/6051 Database Theory, University of Cincinnati
(Group 9: Abhinav Sapkota, Mason Hall, Shiv Raj Mukherjee).

## Requirements

- Go 1.26 or newer (see `go.mod`)
- No other dependencies; everything uses the Go standard library

## Quick start

```bash
git clone https://github.com/UC-DBT-Group9/CAPP.git
cd CAPP
go test ./...
```

### Run the demo

The demo stores a small CSV table, runs the same filter with pushdown and with
pull, plans a query with CAPP, and prints the dollar cost of the run.

Start two storage workers, each in its own terminal:

```bash
go run ./cmd/storage_worker --port 6789
go run ./cmd/storage_worker --port 6790
```

Then, in a third terminal, run the coordinator demo:

```bash
go run ./cmd/kv_server
```

## Simulating cloud conditions (throttling)

On one machine, transfer between processes is nearly instant, so pushdown and
pull take about the same time. Each storage worker accepts optional throttle
flags so it behaves more like cloud storage. All are off by default.

| Flag | Meaning |
|---|---|
| `--net-mb-per-sec` | Network bandwidth back to the coordinator, in MB/s |
| `--scan-mb-per-sec` | Scan speed for pushed-down Selects at storage, in MB/s |
| `--select-slots` | Maximum Selects running at once (limited storage CPU) |
| `--latency-ms` | Fixed delay added to every request, in milliseconds |

Example:

```bash
go run ./cmd/storage_worker --port 6789 --net-mb-per-sec 50 --scan-mb-per-sec 200 --select-slots 2
```

## Experiments

`experiments/` holds the programs that produced the results in our final
report, the results themselves, and the notebook that plots them.

| Path | Contents |
|---|---|
| `experiments/query1/` | Query 1: `l_orderkey < X`, swept from 0 to 50,000 in steps of 50 |
| `experiments/query2/` | Query 2: Query 1 plus `l_returnflag = 'N' AND l_linestatus = 'O'` |
| `experiments/query1_no_snapshot/` | First version of Query 1, without per-query usage snapshots |
| `experiments/experiment_results_*.csv` | Results; `_NEW` files are the runs used in the report |
| `experiments/CAPP_experiment_results.ipynb` | Notebook that draws the report's graphs |

Each run executes the query under CAPP, NeverPushdown and AlwaysPushdown, takes
a usage snapshot before and after every query, and prices it with the default
rates. The oracle then records the cheaper of the two fixed plans for each X.

### Data

The runners read `internal/testdata/lineitem_truncated.csv`: the first 50,000
rows of the TPC-H `LINEITEM` table, comma-separated, with no header row. To
make it, generate `lineitem.tbl` with TPC-H `dbgen`, keep the first 50,000
lines, and turn the `|` separators into commas (dropping the trailing `|`).

### Reproducing a run

From the repository root, start one storage worker, then run an experiment in
a second terminal:

```bash
go run ./cmd/storage_worker --port 6789
go run ./experiments/query1
```

The CSV results are written to the current directory. Use
`./experiments/query2` for Query 2. To redraw the graphs:

```bash
cd experiments
pip install pandas seaborn matplotlib jupyter
jupyter notebook CAPP_experiment_results.ipynb
```

## Planning policies

`NewPlanner(coord, policy)` supports three policies. `Plan(query, policy)` can
override the planner's policy for a single call:

| Policy | Behavior |
|---|---|
| `kv.NeverPushdown` | Pull the raw object and filter on the coordinator |
| `kv.AlwaysPushdown` | Push the filter and projection to the storage worker |
| `kv.CAPP` | Estimate the dollar cost of both plans and choose the cheaper one |

The hindsight **oracle** (`kv.Oracle`) runs a query both ways and reports which
plan was actually cheaper. It is the baseline CAPP is compared against.

## How CAPP estimates cost

1. **Statistics.** When a CSV object is stored, the worker scans it once and
   records per-column row counts, min/max values, distinct counts, null counts,
   and a 16-bucket histogram for numeric columns.
2. **Selectivity.** From those statistics, CAPP estimates the fraction of rows
   a filter keeps: equality uses 1 / distinct values, ranges use the histogram,
   and AND / OR combine the parts.
3. **Cost.** CAPP prices each plan with the PushdownDB AWS rates (S3 Select
   scan and return charges, requests, transfer, and compute time) and picks the
   cheaper plan. Bytes are counted as CSV text for both plans, matching how
   S3 Select bills.

| Operation | Cost |
|---|---|
| S3 Select | $0.002/GB scanned, $0.0007/GB returned |
| Requests | $0.0004 per 1,000 |
| Transfer | Free in-region (default) |
| Compute | $2.128 per hour |

Actual usage and cost are tracked by each worker and the coordinator
(`KVServer.GetUsage`). To get one query's cost, take a usage snapshot before
and after it and use `SystemUsage.Since`.

## Repository layout

```
cmd/kv_server/        Coordinator demo
cmd/storage_worker/   Storage worker (with throttle flags)
internal/
  kv_store.go         Storage worker RPC: Put, Get, Select, usage, statistics
  kv_server.go        Coordinator: talks to workers over RPC
  csv.go, schema.go   CSV objects, schemas, and tuple parsing
  expr.go, value.go   Predicate expressions and typed values
  logical.go          Logical plan nodes (scan, filter, project, limit)
  physical.go         Physical operators (local scan, remote scan, ...)
  planner.go          Planning policies, including CAPP
  cost.go             Cost model used by CAPP
  stats.go            Per-column statistics and selectivity estimation
  histogram.go        Equi-width histograms
  measure.go          Push-vs-pull measurement and byte counting
  usage.go            Usage tracking and pricing
  oracle.go           Per-query cost and the hindsight oracle
  throttle.go         Storage-side throttling
docs/slides/          Presentation slides
experiments/          Experiment runners, results, and plotting notebook
```

## Known limitations

- Supports filter and projection pushdown; no joins, aggregation, or caching.
- Storage workers keep all data in memory (about 64 GB of RAM per 1 GB of
  CSV), so our experiments used 50,000 rows of TPC-H `LINEITEM`.
- The cost model assumes a fixed compute speed (100 MB/s). Calibrating it from
  measured runs, or running with throttling enabled, is needed for CAPP's
  choices to match real costs in a given environment.

## License

MIT. See [LICENSE](LICENSE).
