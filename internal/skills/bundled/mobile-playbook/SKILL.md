---
name: mobile-playbook
description: Mobile reverse-engineering and pentest playbook — Android (APK triage, manifest/Network Security Config audit, DEX analysis, Frida/Xposed hook patterns, SSL pinning bypass, keystore/backup/IPC surfaces) and iOS (IPA parsing, class-dump, runtime hooks, keychain, jailbreak/pinning checks), mapped to the app's apk_extract/dex_analyze/config_audit toolchain with shell_run for device-side work.
---

# Mobile playbook (Android / iOS)

Companion to `binary-re-playbook` for app targets. Static analysis
runs natively in-app (`apk_extract`, `dex_analyze`, `config_audit`);
anything device-side (frida, adb, simulators) is `shell_run` against
devices/emulators the user controls.

## Android — static chain (native, start here)

1. **Extract**: `apk_extract` on the APK/AAB — manifest, DEX,
   resources, native libs, signature info. Split APKs: extract the
   base + relevant config splits; note missing splits in the finding.
2. **Manifest audit**: `config_audit` (or read AndroidManifest.xml
   from the extract) — `android:debuggable`, `allowBackup`,
   `exported` components (activity/service/receiver/provider),
   `usesCleartextTraffic`, permission over-reach (`READ_SMS` in a
   flashlight app), `networkSecurityConfig` reference, deep-link
   schemes/host autoVerify.
3. **Network Security Config** (XML in the extract): trust anchors,
   `cleartextTrafficPermitted`, pin-set entries. Pinning config
   drives whether plain MITM works (see pinning section).
4. **Code**: `dex_analyze` — classes/methods of interest by package
   name; hunt order: auth/login classes, crypto helpers
   (`javax.crypto`, `okhttp3` interceptors), API base URLs,
   `WebSettings`/`addJavascriptInterface` (WebView bridges),
   `SharedPreferences`/`SQLiteDatabase` usage for storage findings.
5. **Strings/IOCs**: `strings_extract` on the extract dir
   (`grep_files` for `https://`, API paths, `AKIA`, hardcoded
   tokens), `credential_exposed` on the source-ish extract for
   embedded secrets — Firebase keys (`AIza`), Google Maps keys,
   third-party API tokens in strings.xml or BuildConfig.
6. **Native libs**: `elf_analyze` on `lib/<abi>/*.so` (see
   `binary-re-playbook` for the ELF lane); JNI bridges (`Java_*`
   symbols) mark where the real logic left Java.

## Android — dynamic & device-side (`shell_run`, user's device/emulator)

- **adb basics**: `adb install`, `adb shell`, `adb backup` (works
  when `allowBackup=true` → app data exfil without root),
  `adb shell run-as <pkg>` (debuggable builds = full data read).
- **Frida hook patterns** (frida-server running on the device):
  - SSL pinning bypass: hook `okhttp3.CertificatePinner$check$okhttp`,
    `javax.net.ssl.X509TrustManager` (replace with permissive),
    `ConscryptEngineSocket`, or just use objection:
    `objection -g <pkg> explore` → `android sslpinning disable`.
  - Root detection: hook `Runtime.exec` (su), `File.exists` on su
    paths, SafetyNet/Play Integrity response builders.
  - Crypto key extraction: hook `javax.crypto.Cipher.doFinal` +
    `SecretKeySpec.<init>` — dump plaintext keys/IVs at call time.
  - Intent/IPC probing: hook `Activity.startActivity` and
    `ContentProvider.call` to map the IPC surface you found static.
- **Xposed/LSPosed modules** for persistent hooks when Frida is
  detected (anti-Frida via maps scanning is common).
- **Objection** one-liners cover 80%: `android hooking list
  activities`, `android intent launch_activity`, `android keystore
  list`.
- Drozer-style IPC checks (exported providers): path traversal /
  injection on `content://` URIs — craft with `shell_run` +
  `adb shell content query`.

## Android — storage & secrets surfaces (finding checklist)
- SharedPreferences/XML in `/data/data/<pkg>/shared_prefs/` (via
  run-as or backup) — tokens, user data at rest.
- SQLite databases — unencrypted user data, cached auth.
- Keystore misuse — keys exported to files, ECB usage, hardcoded
  keys in DEX (from step 5 static).
- External storage (`/sdcard/Android/data/<pkg>/`) — PII written
  world-readable.
- Logs — `logcat` leaking tokens/PII (`adb logcat` during a login
  flow).
- Backup extraction: `adb backup -apk <pkg>` + `dd` of the .ab file
  (abe.jar unpack) — a clean, non-root exfil demo when
  `allowBackup=true`.

## Android — network interception
1. Emulator/user device with proxy → `proxy_listen` on the host,
   device wifi proxy points at it, install the app's CA cert (user
   store on Android <7; system store needs root/magisk module ≥7).
2. Without pinning: traffic lands in `proxy_flows` → replay with
   `proxy_replay` (in-scope host only) → findings via
   `credential_exposed` on captured flows.
3. With pinning (config or code): Frida bypass above, or repackage:
   patch NSC in the extract (`config_audit` output → edit →
   `apktool b` + re-sign via `binary_sign` with a user key → install).
   Repackaging breaks Google Play signatures — fine for analysis,
   note it in the report method.

## iOS — static (user-side tooling guided by app tools)
1. `file_identify`/`sample_meta` on the .ipa (it is a zip);
   `metadata_extract` for provisioning/embedded info.
2. Unpack (`shell_run unzip`), then read:
   `Info.plist` (`NSAppTransportSecurity` — `NSAllowsArbitraryLoads`
   is the cleartext finding), embedded.mobileprovision (entitlements),
   `*.app/<binary>` → `macho_analyze` (Objective-C classes are in
   the binary; `decompile_hint` for the disassembly lane).
3. Class dump: `shell_run` `class-dump -H <binary>` (ObjC) — Swift
   symbols via `strings_extract`. The class list = your hook map.
4. `credential_exposed` on resources/bundles — embedded keys,
   endpoint lists, debug menus.

## iOS — dynamic (jailbroken device the user owns)
- Frida via Cydia/Sileo (`frida` package), hook patterns:
  - Pinning bypass: hook `NSURLSession` delegates
    (`didReceiveChallenge`), `SecTrustEvaluateWithError`, or
    objection → `ios sslpinning disable`.
  - Jailbreak detection: hook `stat`/`fopen` on `/Applications/
    Cydia.app` paths, `sysctl` fork checks, dyld image list scans.
  - Keychain: `ios keychain dump` (objection) after grabbing the
    unlock token from the user's session — findings: plaintext
    secrets in keychain accessible while unlocked.
- Scrnsht/IPC: `xcrun simctl` for simulator flows; URL scheme
  probing (`<scheme>://` from Info.plist CFBundleURLTypes) via
  `x-crash` style fuzz on the scheme handlers.

## Findings and severity mapping (mobile-shaped)
- Embedded secrets (`credential_exposed` hits in the APK): severity
  rides on what the key opens — Firebase DB = high, maps key = low.
- Exported components: only a finding when reachable effect is shown
  (POC intent via adb), not "exported=true" alone.
- Cleartext/ATS exemptions: show the actual cleartext credential
  transit from the proxy capture, not just config presence.
- Pinning present + bypass documented = method note, not a finding
  (pinning is a control, its bypass in your lab ≠ vulnerability).
- `finding_create` with `cwe` (CWE-312 storage, CWE-798 hardcoded
  keys, CWE-295 cert validation) + repro steps that name the device
  context (emulator API level, rooted/jailbroken or not).

## Device-side hygiene
- Devices/emulators used for engagements are the user's; the app
  orchestrates via `shell_run` and never assumes a connected device —
  check `adb devices` output first and say what is attached.
- Repackaged APKs and dumped data stay in the task workdir;
  re-signed builds use `binary_sign` manifests so the report can
  distinguish original vs tampered artifacts.
- Real-user test accounts only; a tested app whose backend belongs
  to a third party (e.g. logging SaaS) is out of scope for active
  testing regardless of app ownership.
