"""Compile bench with go test -c, then run independent library lifecycles.

The test executable includes the loopback HTTP fixture. CPU, RSS and process
I/O counters include that fixture, SQLite and the Go runtime. The digest
excludes the ephemeral loopback port after validating every complete URL.
"""
import argparse
import json
import os
from pathlib import Path
import subprocess
import threading

if os.name == "nt":
    import psutil


def rss(pid):
    if os.name == "nt":
        return psutil.Process(pid).memory_info().rss
    pages = int(Path(f"/proc/{pid}/statm").read_text().split()[1])
    return pages * os.sysconf("SC_PAGE_SIZE")


def snapshot(pid):
    if os.name != "nt":
        stat = Path(f"/proc/{pid}/stat").read_text().rsplit(")", 1)[1].split()
        io = dict(line.split(": ") for line in Path(f"/proc/{pid}/io").read_text().splitlines())
        return dict(cpu_ms=(int(stat[11]) + int(stat[12])) * 1000 / os.sysconf("SC_CLK_TCK"),
                    read_bytes=int(io["rchar"]), write_bytes=int(io["wchar"]),
                    read_ops=int(io["syscr"]), write_ops=int(io["syscw"]))
    proc = psutil.Process(pid)
    io = proc.io_counters()
    cpu = proc.cpu_times()
    return dict(cpu_ms=(cpu.user + cpu.system) * 1000, read_bytes=io.read_bytes,
                write_bytes=io.write_bytes, read_ops=io.read_count, write_ops=io.write_count)


def run(args, trial):
    env = dict(os.environ, STRM_BENCH_SAMPLE="1", STRM_BENCH_VIDEOS=str(args.videos),
               STRM_BENCH_LAYOUT=args.layout, STRM_BENCH_LATENCY_MS=str(args.latency))
    if args.scratch:
        scratch = Path(args.scratch).resolve()
        scratch.mkdir(parents=True, exist_ok=True)
        env.update(TMP=str(scratch), TEMP=str(scratch), TMPDIR=str(scratch))
    cmd = [str(Path(args.binary).resolve()), "-test.run=^$", "-test.bench=^BenchmarkGeneration$",
           "-test.benchtime=1x", "-test.timeout=4h", "-test.v"]
    with subprocess.Popen(cmd, env=env, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                          stderr=subprocess.STDOUT, text=True, encoding="utf-8", errors="replace") as child:
        pid = child.pid
        states = {}
        rows = 0
        for raw in child.stdout:
            line = raw.rstrip()
            if "PERF_BEGIN " in line:
                stage = line.split("PERF_BEGIN ")[1]
                stop = threading.Event()
                peak = [rss(pid)]
                def sample():
                    while not stop.wait(0.01):
                        peak[0] = max(peak[0], rss(pid))
                monitor = threading.Thread(target=sample)
                monitor.start()
                states[stage] = snapshot(pid)
                child.stdin.write("\n")
                child.stdin.flush()
            elif line.startswith("PERF_END "):
                stage = line.split()[1]
                values = snapshot(pid)
                peak[0] = max(peak[0], rss(pid))
                stop.set()
                monitor.join()
                states[stage] = {k: round(v - states[stage][k], 3) for k, v in values.items()}
                states[stage]["sampled_peak_rss"] = peak[0]
                child.stdin.write("\n")
                child.stdin.flush()
            elif line.startswith("PERF_RESULT "):
                row = json.loads(line[12:])
                row.update(states[row["stage"]], trial=trial)
                with open(args.output, "a", encoding="utf-8") as out:
                    out.write(json.dumps(row, ensure_ascii=False) + "\n")
                rows += 1
                print(trial, row["layout"], row["videos"], row["stage"], row["ms"], flush=True)
            elif len(line) < 500:
                print(line, flush=True)
        if child.wait() or rows != 3:
            raise RuntimeError("benchmark did not complete")


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("binary")
    parser.add_argument("output")
    parser.add_argument("--videos", type=int, default=1000)
    parser.add_argument("--layout", choices=["nested", "shallow", "flat", "paced"], default="nested")
    parser.add_argument("--latency", type=int, default=0)
    parser.add_argument("--trials", type=int, default=5)
    parser.add_argument("--scratch")
    args = parser.parse_args()
    for trial in range(1, args.trials + 1):
        run(args, trial)
