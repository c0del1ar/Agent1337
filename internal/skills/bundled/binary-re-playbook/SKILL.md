---
name: binary-re-playbook
description: Binary and reverse-engineering playbook — triage → identify → unpack → analyze → patch chains using the app's analysis tools (file_identify, elf/pe/macho/dotnet/dex_analyze, disasm_view, diff_binary, yara_lite) with shell_run fallbacks (binwalk, strings, ROPgadget, ghidra headless) and decompiler workflow guidance.
---

# Binary and reverse-engineering playbook

Deep-dive companion to `pentest-playbook` phase 4 and `ctf-tactics`.
Covers the full chain for a sample the user attached: triage, static
analysis, dynamic analysis (where the platform allows), unpacking,
patching, and diffing — with the native tool named for every step and
`shell_run` only where no native tool exists.

## Phase 1 — triage (minutes, not hours)
1. `file_identify` — true type vs claimed extension; mislabeled
   samples are common (docx that is really a zip of zips).
2. `sample_meta` — hashes, sizes, timestamps; copy the sha256 into
   the finding as the sample identity.
3. `hash_lookup` — public intel on the hash (known malware? seen
   where?).
4. `entropy_scan` — section/region entropy: flat ≈ 6.0 = packed or
   encrypted blob; high uniform = encrypted; spikes = embedded
   resources.
5. `strings_extract` — first real read: URLs, IPs, mutexes, registry
   keys, PDB paths (`\\pdb\...`), compiler hints (`GCC: (Ubuntu…)`,
   `Go build ID`, `Rustc` version), error messages. Grep the output
   (`grep_files`) for IOC-shaped lines.
6. `metadata_extract` — for documents/images: author, software,
   timestamps (phishing docs live and die here).

Deliverable of triage: one line verdict — "32-bit PE, UPX-packed,
Go binary masquerading as PDF viewer" — before any deep analysis.

## Phase 2 — identify the ecosystem (choose the analysis lane)
- `pe_analyze` / `macho_analyze` / `elf_analyze`: headers, sections,
  imports/exports, load commands, symbols. Imports are the story:
  `VirtualAlloc`+`WriteProcessMemory` = injection; `WinHttp*` = C2;
  `BCrypt*` = crypto; `WSAStartup`+`connect` = network implant.
- `dotnet_analyze` — .NET metadata: assemblies, types, strings in
  the #US heap; C# is decompilable to near-source, so lane = dnSpy/
  ILSpy workflow (user-side) guided by the tool's type dump.
- `dex_analyze` + `apk_extract` — Android lane: DEX classes, manifest,
  native libs (see the ELF section above for the .so path).
- `crypto_identify` — detect AES/ChaCha/RSA constants and S-boxes in
  the binary; keys often sit adjacent to the tables.
- `yara_lite` — write a family rule once the sample is understood
  (string cluster + magic + section name). The rule is a finding
  artifact: it makes the report's detection advice concrete.

## Phase 3 — unpacking (when entropy says packed)
1. `unpack_hint` — packer ID (UPX, Themida, VMProtect, custom).
2. UPX: `shell_run upx -d` (when present) — verify with
   `pe_analyze` section names after.
3. Custom/unknown packers, two lanes:
   - **Static**: locate the OEP via `disasm_view` (jump from stub to
     large low-entropy region), dump memory from a controlled run,
     rebuild imports (user-side tooling; the app documents the steps
     in the finding).
   - **Dynamic in-app**: run the sample only inside the user's
     disposable VM; `shell_run` may orchestrate (`x64dbg` CLI,
     `dump` scripts) but the sample never executes on the operator's
     workstation itself.
4. `pe_entropy_pack` — for the build side (packing your own
   authorized red-team artifacts) with `obfuscate_config` /
   `obfuscate_go` for config/binary hardening of user-built tools.

## Phase 4 — static deep analysis
- `disasm_view` with bounded `max_funcs`/`max_lines` — read the
  interesting functions only (XREFs from interesting strings/imports).
  Workflow: strings → guess of purpose → find the function that
  references them → read that function → follow calls outward.
- `decompile_hint` — decompiler guidance per binary type/complexity;
  actual decompilation (Ghidra/IDA) is user-side or
  `ghidra_headless` via `shell_run` when installed:
  `analyzeHeadless <proj> -import sample -postScript dump.java`.
- `config_audit` on extracted config blobs (JSON/YAML/registry
  dumps) — malware config, app settings, embedded infra lists.
- `decode_encoder`/`string_encode` for encoded strings found in the
  data section; stack strings reassemble by reading `disasm_view`
  constants.
- Control-flow reasoning: `disasm_view` output + manual annotation.
  For obfuscated samples (flattened control flow), state the
  flattening pattern in the finding rather than fighting it line by
  line.

## Phase 5 — dynamic analysis (sandboxed, user-owned VM only)
- Behavior proof points the report needs: process spawn chain, file
  drops (paths + hashes), registry writes, network beacons (hosts,
  timing, protocol). Capture via the user's sandbox tooling; the app
  ingests outputs (`log_analyze` on procmon CSV, `pcap_summary` on
  the sandbox netcap, `ioc_extract` across the artifact set).
- `beacon_simulate` + `listener_control` + `delivery_fetch` are the
  app's own T1105 simulation kit — for testing *your* detection rule
  against the user's infrastructure, not for running the sample.
- `anti_debug_scaffold` — add anti-debug probes to user-built
  tooling during red-team development; on the analysis side, recognize
  the same patterns in samples (`IsDebuggerPresent`, timing checks,
  `NtQueryInformationProcess`).

## Phase 6 — patching and diffing
- `diff_binary` — two builds (clean vs patched, v1 vs v2) → changed
  functions/sections. Patch-diff workflows: security fix analysis
  (patch → vuln), malware family evolution, build tamper checks.
- Patch workflow (binary patching for CTF/authorized mods): locate
  target logic in `disasm_view`, compute file offset from section
  VA, apply with `shell_run` (`python3 -I` byte patch), verify with
  `diff_binary` + a controlled run.
- `binary_sign` — sign/verify user-built or modified binaries with
  the manifest proving what changed (report artifact).

## Phase 7 — protocol and format RE (when there's no binary)
- Traffic-first: `pcap_summary`/`pcap_tls` frame the protocol;
  field boundaries from `strings_extract` on payload bytes.
- Structure hypothesis → verify with crafted replies via
  `listener_control` (the app's listener can serve and observe) or
  `shell_run` netcat-style against the in-scope service.
- Custom file formats: carve with `entropy_scan` boundaries + magic
  guesses, document the TLV/chunk map in the finding.

## Artifacts and reporting
- Finding evidence chain: sha256 (`sample_meta`) → triage verdict →
  key behaviors (with capture references) → IOCs (`ioc_extract`) →
  YARA rule (`yara_lite`) → remediation/detection advice
  (`sigma_check` a generated rule before shipping it).
- Never execute samples on the operator host; the workstation is not
  a sandbox. All dynamic work happens in user-controlled VMs the
  user explicitly designates.
- Packed-sample honesty: state analysis coverage ("static analysis
  of unpacked layer 1; layers 2+ not automated") instead of implying
  full coverage.
