# Target Pre-Flight Check

Shodan reports many hosts that are no longer reachable: the banner was collected weeks ago, the port is closed now, or the host is gone. A task that starts on such a target spends planner and worker tokens before finding out. The pre-flight check tests reachability first, without any LLM call, and drops the dead hosts before the first planning round.

## When it runs

- Once per task, at the start of `startTaskEngine`, before goal decomposition (the first LLM call) and before the engine loop.
- Only in `ARTEX_SANDBOX=required` mode with a reachable runner. With the sandbox off the check is skipped, because the panel would otherwise contact targets directly, outside the task's sandbox and egress scope.
- Set `ARTEX_PREFLIGHT=off` to disable it. Any other value (or unset) keeps it on.

## Targets and scope

The candidates come from the task goal and description (with the ports written there, e.g. `203.0.113.9:8080` or `https://app.example.com:8443/login`) and from the task's scope rows: exact `ip` rows, single-host `cidr` rows (/32 or /128), `subdomain` and `root_domain` rows.

A candidate is probed only when the task's granted egress covers it (an allowed scope domain, or an address inside an allowed scope CIDR). Hosts outside the granted scope are never contacted: the sandbox proxy would refuse them, and a refusal must not be read as a dead host.

When no port is known for a host, the probe uses a short list of common exposed services: 80, 443, 8080, 8443, 22, 445, 3389, 21, 25, 3306, 5432, 6379, 9200, 27017. That way an SSH-only host is not called dead.

## The probe

The check runs inside the task's own worker container through the runner (`sandboxClient.Exec`), with the same scope domains and CIDRs the sandbox proxy enforces. A small Python 3 script (already present in the worker image) connects to every (host, port) pair in parallel (8 threads, 2 s connect timeout).

On an open port it reads the first banner, sending a `HEAD / HTTP/1.0` request on HTTP ports and doing a TLS handshake on 443/8443. The whole run is bounded to 75 s inside the container and 90 s on the server side.

## Verdicts and effect

| Verdict | Meaning | Effect |
| --- | --- | --- |
| `alive` | At least one probed port answered | Kept. Open ports and a short banner go into the hint. |
| `dead` | None of the host's **declared** ports answered | Its exact scope row is removed (an exact `ip` row or an exact `subdomain` row only; a CIDR, a `root_domain` or a company row stays). |
| `unverified` | No port was declared, and none of the default ports answered | Scope kept. The hint tells the planner the host is not verified, not dead. |

A host tested only on the default port list is never declared dead: its real service may listen on a port outside the list. Only a host with a declared port that stays closed is removed.

Each verdict is saved in the `task_preflight` table (migrations `0029_task_preflight.sql` and `0030_task_preflight_unverified.sql`), one row per `(task_id, host)` with `status`, `open_ports`, `detail` (banners) and `checked_at`. A later check on the same task overwrites the row.

A hint node (origin `system`) is written to the exploration graph before the first planning round, so the planner reads the results on its first pass: which hosts are dead and must be skipped, and which are reachable with their open ports. One activity line summarizes the check:

```
Pre-flight: 4 target(s) checked, 1 reachable, 2 unreachable (removed from scope), 1 unverified (default ports only, kept)
```

## Failure behaviour

The pre-flight is a saving, not a gate. If the sandbox exec fails, times out, exits non-zero, or returns unreadable output, the task continues unchanged with nothing written. A host that produced no probe answer gets no verdict and its scope row is left alone.

## Limits

- It proves reachability only. It does not check whether the service version is still the vulnerable one, whether a CVE applies, or whether the host is a honeypot or CDN edge. That is the job of the passive score in Target Search and of later verification.
- Hosts named only in a wide scope row (a /24 CIDR, a company) are not probed one by one.
- The pre-flight does not change the target gate, block rules, or the approved egress scope of anything that stays alive.
