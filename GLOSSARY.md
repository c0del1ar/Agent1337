# Agent1337

A local-first security investigation compositor: operators run authorized security work as tasks, targets, playbooks, and evidence — the agent is co-pilot, not the product.

## Language

### Disciplines

**Bug bounty hunting**:
Testing targets inside a rewarded, authorized program's scope, from surface discovery through verified, reportable findings.
_Avoid_: bounty hunting, BB

**Red teaming**:
Simulating realistic attacker operations — payload delivery, credential access, privilege escalation, lateral movement, command-and-control-style channels — against authorized targets.
_Avoid_: offensive ops, pentest

**Blue teaming**:
Building and validating detections so defensive coverage matches real attacker behavior: log analysis, detection rules, hardening checks.
_Avoid_: defense, SOC work

**Purple teaming**:
Executing an attack technique while checking whether defenses detect it, producing explicit coverage-or-gap evidence per technique.
_Avoid_: purple exercise

**Offensive utility**:
A capability any discipline reaches for — payload crafting, encoding chains, hash cracking, wordlists, listener simulation — not a discipline of its own.
_Avoid_: hacking tools

### Scope & safety

**Program scope**:
The set of targets a project is authorized to test, synced from bug bounty programs or entered by hand.
_Avoid_: target list

**Scope guard**:
The enforcement that blocks activity toward targets outside the loaded program scope. Per project, opted in, and no operating mode bypasses it.
_Avoid_: scope check

**Offensive tool class**:
A tool whose operation is restricted to targets inside a loaded program scope, and which always requires operator approval before execution.
_Avoid_: dangerous tool, red tool

### Workflows & simulation

**Template scan**:
A template-driven scan of in-scope targets for known vulnerability patterns, producing verified findings with proof.
_Avoid_: vuln scan, nuclei run

**Operator-owned listener**:
A network endpoint under the operator's control that simulation traffic may call back to — the only permitted callback destination for simulated command-and-control flows.
_Avoid_: C2 server

### Tool kinds

**Binary wrapper**:
A tool that delegates execution to a specialist program installed on the operator's machine, feeding results back into structured task output.
_Avoid_: shim, shell-out
