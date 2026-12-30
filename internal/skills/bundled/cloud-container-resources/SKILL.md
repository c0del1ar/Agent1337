---
name: cloud-container-resources
description: Cloud and container attack reference — metadata endpoints (AWS/Azure/GCP), SSRF-to-IMDS chains via ssrf_fetch, credential exposure patterns via credential_exposed, Kubernetes/kubelet/etcd paths, Docker socket abuse, and where to read further (hackingthe.cloud, cloudgoat, CVE references).
---

# Cloud and container resources

Reference for testing cloud workloads and containers with the app's
native tools. The native tools probe and detect; anything beyond
(assumed-role chains, IAM mutation, kube API writes) is a `shell_run`
workflow with the cloud CLI against credentials the user controls.

## Metadata endpoints (the IMDS map)

| Cloud | Endpoints | Notes |
|---|---|---|
| **AWS** | `http://169.254.169.254/latest/meta-data/`, `/iam/security-credentials/`, `/latest/api/token` (IMDSv2 PUT), `/latest/user-data`, `/latest/dynamic/instance-identity/document` | IMDSv2 needs `PUT` + `X-aws-ec2-metadata-token` header; IMDSv1 is plain GET. `ssrf_fetch` cannot PUT — IMDSv2 via SSRF usually needs a redirect/forwarding trick (e.g. SSRF into a proxy that converts). ECS: `169.254.170.2/v2/credentials/`. EKS pod identity: `169.254.170.23/v1/credentials/`. Lambda: env vars, not IMDS. |
| **Azure** | `http://169.254.169.254/metadata/instance?api-version=2021-02-01` (needs `Metadata: true` header), MSI token: `/metadata/identity/oauth2/token?resource=https://management.azure.com/` | Header requirement = header-injection CRLF trick or a proxy that adds headers. |
| **GCP** | `http://metadata.google.internal/computeMetadata/v1/` (needs `Metadata-Flavor: Google`), `.../instance/service-accounts/default/token` | Also `metadata.google.internal` resolves internally; SSRF must hit it by name. |
| **Alibaba/OCI/others** | similar `100.100.100.200` (Aliyun), `169.254.169.254` variants | Same pattern: header-gated token endpoints. |

Chain with the app:
1. Find an SSRF: `param_mine` for hidden params, `web_vuln_probe`
   candidates, `ssrf_fetch` to confirm fetchable URLs.
2. `ssrf_fetch` on the metadata endpoints above (IMDSv1/headers-off
   variants). The tool returns the fetched body — an IAM session blob
   or OAuth token shows up verbatim.
3. Pipe the response through `credential_exposed` (attach the saved
   body via `sample`) to inventory what leaked (AKIA keys, bearer
   tokens, connection strings).
4. What to do with valid cloud creds (enumerate → assume-role → find
   the path to data) is a `shell_run` workflow with the cloud CLI:
   `aws sts get-caller-identity`, `az account show`,
   `gcloud auth list` — against creds the user supplied or that the
   engagement's finding produced. Document the exact commands in the
   finding; never paste live tokens into chat beyond what the finding
   needs (use the `redact` behavior).

## Where cloud secrets actually leak (check these first)
- Config files in repos/bundles: `.env`, `application.yml`,
  `web.config`, `settings.py`, Terraform state (`.tfstate` — full
  creds in plain text), `appsettings.json`, `config/deploy` scripts.
- `js_analyze` on frontend bundles: embedded API keys, map tokens,
  debug endpoints.
- `credential_exposed` patterns cover self-identifying prefixes
  (AKIA, ghp_, sk_live_, AIza, xoxb,_GOOGLE_, Azure conn strings) —
  scan any fetched body or attached file through it.
- Container registries with public images: layer history in
  `docker history` / image config JSON (env block) — pull with
  `shell_run` (`skopeo`/`crane` if installed) and inspect the config
  blob with `read_file`.
- CI logs (public job logs on GitHub Actions/GitLab CI): dorks
  `site:github.com "AKIA" "runs"` — always confirm before claiming.

## Kubernetes / container surfaces

| Surface | What to check | How |
|---|---|---|
| kube-apiserver (unauthenticated) | `/version`, `/api`, `/api/v1/nodes` (401 vs 200), anonymous-auth | `http_probe` + `ssrf_fetch` from an SSRF position; `shell_run` `kubectl --insecure-skip-tls-verify` against in-scope clusters. |
| kubelet (10250/10255) | `/pods`, `/runningpods/`, `/run`, `/exec` — 10255 read-only often forgotten | `http_probe` ports; `ssrf_fetch` `/pods` to dump secrets/mounts. |
| etcd (2379/2380) | unauthenticated `curl /version`, key dump via etcdctl if reachable | `http_probe`; `shell_run` `etcdctl` only from a position the user controls. |
| Dashboard | `/api/v1/namespaces/kubernetes-dashboard/services/...` proxy paths, skip-login | `web_crawl` + `http_probe`. |
| Docker socket (2375/2376, /var/run/docker.sock) | `GET /version` unauthenticated = game over | `http_probe` 2375; SSRF → `http://socket-host/version`. Mount-based escape is a `shell_run` workflow on a host the user controls. |
| Container escape classics | `--privileged` (all devices + CAP_SYS_ADMIN), `sys_ptrace`, cgroup v1 `release_agent` write, cgroup v2, `/proc/sys/kernel/core_pattern` pipe, CVE-2019-5736 (runc), hostPID/hostNetwork pods, serviceaccount token → API | Detection from inside a container is `shell_run` (`capsh --print`, `cat /proc/1/cgroup`, mount checks); do this on machines the user owns. |
| Service account token inside a pod | `/var/run/secrets/kubernetes.io/serviceaccount/` (token, ca.crt, namespace) | From an in-scope shell position: read + use against the API; scope API calls to what the finding needs. |

## Recon into cloud (native tools)
- Hosts on cloud IPs: `ip_geo` + `ripe_stat`/`peeringdb_asn` tell you
  AWS/GCP/Azure by ASN before you guess hostnames.
- `shodan_internetdb` on cloud IP ranges shows exposed services
  (including open 10250/2375/9200 patterns) — passive, safe.
- `cert_transparency` on cloud-hosted apps surfaces internal-name
  patterns (`.internal`, `.svc.cluster.local` leak into SANs).
- `blocklist_check`/`greynoise_community` to know if an IP is already
  a known scanner/before you attribute anything to the target.

## Reference libraries (where to read deeper)
- **hackingthe.cloud** — per-cloud technique wiki (metadata, escape,
  IAM privesc paths). The best structured reference for all three.
- **CloudGoat / TerraGoat / cloudgoat scenarios** — vulnerable-by-
  design environments to rehearse IAM privesc chains.
- **AWS IAM privesc references** (Rhino Security Labs "AWS IAM
  Privilege Escalation — methods and mitigation"), Pacu docs for
  module maps.
- **Kubernetes**: attack matrix (microsoft/kubernetes-threat-matrix),
  `kubeletctl`, `kdigger` (container detection), Aqua/Box blogs on
  escape techniques.
- **Docker**: `docker_socket` escape write-ups (Mother/FSecure),
  `deepce` script (read-only reference for technique names).
- **SSRF→IMDS**: "SSRF to RCE in the cloud" class write-ups (Ebrahim
  Hegazy, Orange Tsai proxylogon-era talks), can-i-take-over-xyz for
  edge services.
- **Misconfig checklists**: CIS Benchmarks per cloud, Security Hub /
  Defender for Cloud / GCP SCC controls — mirror these when writing
  hardening findings (`defense-hardening` pairs with this skill).

## Finding + reporting hooks
- Confirmed metadata access / exposed kubelet / open docker API →
  `finding_create` with severity grounded in what the access yields
  (read-only version endpoint ≠ credential dump), evidence task ids,
  and redacted token excerpts (`credential_exposed` with `redact:
  true` for shareable artifacts).
- Version-only endpoints (e.g. kube-apiserver `/version`) are info-
  level: do not inflate severity without an actual data path.
- Hardening recommendations after cloud findings: map to the CIS
  control or cloud-native control (IMDSv2 required, metadata hop
  limit, kubelet anonymous-auth=false, docker socket mounted=never)
  and re-verify with the same probes after the fix.
