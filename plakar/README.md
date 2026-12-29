# plakar benchmark

Profiles plakar's `main` on [Korpus](https://github.com/PlakarKorp/Korpus) every
day at 02:00 UTC, and publishes the report on <https://plakarkorp.github.io/QA/>.

| Scenario | Source | Store |
|---|---|---|
| `fs-fs` | local files | local files |
| `s3-fs` | MinIO | local files |
| `fs-s3` | local files | MinIO |

Each one runs a first backup to an empty store, a second backup of the same
data, a check, a restore and a sync. The restore goes back to where the source
is. The sync goes to an empty store of the same kind.

All of it runs on every core, then with `-cpu 1`. The report has the wall, user
and system time, the memory of plakar and its plugins over time, the CPU usage
of the machine over time, and a CPU flame graph.

[plakar_benchmark](https://github.com/PlakarKorp/plakar_benchmark) compares
released versions over a whole store lifecycle. This one looks inside each
operation.

## Install

On Ubuntu x86_64, as root, with about 150 GB free under `/data`:

    git clone https://github.com/PlakarKorp/QA
    make -C QA/plakar install

`BENCH_ROOT` moves it away from `/data/bench`. To update, pull and install again:
the data and the results stay.

## Use

    plakar-bench run                              # main, every scenario
    plakar-bench run -ref v1.1.15                 # a tag, a branch or a commit
    plakar-bench run -ref refs/pull/123/head      # a pull request
    plakar-bench run -scenarios fs-fs -cpus 16
    plakar-bench report                           # rebuild the pages

A run builds and executes the ref as root. Only measure code you trust.

The report is a static site in `/data/bench/results`: `index.html` is the last
run, and each run has its own directory.

After the daily run, `plakar-bench-publish` puts the last 10 runs on the
`gh-pages` branch, without the raw stacks. It replaces the branch each time. It
needs a deploy key with write access to this repository, and does nothing
without one:

    ssh-keygen -t ed25519 -N '' -C plakar-bench -f /data/bench/deploy_key

The **plakar-bench** workflow starts a run by hand. It needs a self-hosted
runner labelled `plakar-bench` on the machine. `rig/runner.sh` installs one, as a
user that may only run `plakar-bench` through sudo, and prints how to register it.
Its runner group must be limited to this workflow on `main`.

## What the numbers mean

- What an operation reads is in the page cache before it starts. The disk is network
  storage, and its latency would hide plakar's.
- A scenario starts with a new encrypted store and an empty plakar cache.
- Times cover plakar, its plugins and `cached`, until the command returns.
- MinIO runs on the same machine and competes for its cores. The report gives
  the CPU time it used.
- `-cpu 1` limits the plakar process only. The S3 plugin still uses every core.
- `bpftrace` samples all CPUs at 99 Hz during each operation. The script derives from
  Martin Pieuchot's `goprof.bt`.
