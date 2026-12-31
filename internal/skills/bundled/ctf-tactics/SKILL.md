---
name: ctf-tactics
description: CTF and quick-win hacking tactics — a dense trick library (encodings, injection shortcuts, misc vectors, stego, forensics, crypto pwn) mapped to the app's native tools for instant verification, with what to do when no native tool fits.
---

# CTF tactics and quick wins

Use for CTF boxes, challenge binaries, "help me crack this", and
short-horizon pwn. This is the trick-density skill: each entry says
what to try, the exact native call, and the fallback when no native
tool covers it. Deep chains per domain live in the sibling playbooks
(`pentest-playbook`, `exploit-reference-resources`,
`wordlist-payload-resources`).

## Golden rules for speed
1. **Identify before attacking**: `file_identify` → `sample_meta` →
   `hash_identify`/`crypto_identify` on anything unknown. Most "hard"
   challenges die at identification.
2. **Enumeration beats cleverness**: `strings_extract` +
   `entropy_scan` + `grep_files` answer 50% of misc challenges.
3. Prefer the native confirm tool over hand-crafting; fall back to
   `shell_run` only for glue (decode → file → feed to tool).
4. Every decoded artifact lands in the task workdir as data; chain
   via task ids, not copy-paste.

## Encodings and layers (the "stacked wrappers" grind)
- Layered encodings (base64→hex→base32→gzip): `decode_encoder` with
  repeated calls; `shell_run` one-liners for gzip/xz layers
  (`base64 -d | xxd`, `gunzip`), then re-identify each layer with
  `file_identify`.
- Rot13/Caesar/Vigenère: `decode_encoder` for the classics; for
  Vigenère without a key, `shell_run` with python (`-I` …) to brute
  the key length, or read the ciphertext in `read_file` and reason.
- XOR with unknown key: `crypto_identify` for hints; known-plaintext
  via `shell_run` (`python3 -I` XOR with crib); check for single-byte
  keys by scoring printable ratios.
- Multibase/multihash, base85, base45, z85: `decode_encoder` first;
  `string_encode` for the reverse direction when crafting.
- Look for magic prefixes: `strings_extract | head` shows `Salted__`
  (OpenSSL), `$2b$` (bcrypt), `gAAAAA` (Fernet), ` соль` none — match
  against `hash_identify`.

## Web quick wins (when recon-methodology is too heavy)
- `robots.txt`, `/.git/HEAD`, `/.env`, `/.svn/entries`,
  `/server-status`, `/?debug=1`: one `web_fuzz` with `base_path` and
  a tiny custom `wl:` list, or straight `http_probe` on the exact
  paths (status + size differences).
- Hidden params: `param_mine` before manual guessing.
- Default creds on a login form: `password_spray` with the vendor's
  default user/pass pairs as the wordlist (two-column list via
  `wl:`), inside scope.
- Cookie/JWT tampering: `jwt_audit` (alg=none, kid injection, weak
  HMAC secret) and `cookie_audit` (flags, forgery hints) before
  writing a custom exploit.
- SSTI quick test: `ssti_eval` with `{{7*7}}`, `${7*7}`,
  `<%= 7*7 %>`, `#{7*7}` — the tool handles per-engine confirm.
- LFI → RCE ladder: `lfi_read` for `/etc/passwd`, logs, env, then
  wrappers (`php://filter/convert.base64-encode/resource=index`);
  `ssrf_fetch` for `gopher://` and cloud metadata pivots.
- Prototype pollution / express tricks / Next.js middleware bypass:
  `nextjs_middleware_bypass`, `vite_fs_bypass` for the covered CVEs;
  check `js_analyze` on bundles for endpoint hints first.

## Misc / pwn-adjacent
- Format strings, ret2libc, ROP: no native pwn tool — read the binary
  with `elf_analyze` + `disasm_view` (bounded `max_funcs`), extract
  gadgets via `shell_run` (ROPgadget/ropper if installed), reason in
  analysis, craft input with `payload_craft`/`string_encode`, and test
  against a local target you control with `shell_run`.
- Race conditions / TOCTOU in challenge services: `shell_run` with a
  small parallel loop is the honest tool; keep it local.
- Pwn kits (pwntools) run via `shell_run` only against the challenge
  instance the user controls; never treat "the box" as shared infra.

## Stego / media
- Metadata first: `metadata_extract` (EXIF often IS the flag).
- LSB and appended data: `strings_extract`, `entropy_scan` (flat
  tail = appended payload), `binwalk`-style carve via `shell_run`
  (`binwalk`, `foremost`, or `dd` at the JPEG EOI).
- Audio: spectrogram via `shell_run` (`sox ... spectrogram`), then
  read the PNG; morse/binary-in-audio by inspection.
- `yara_lite` with a custom rule to confirm a known stego family.

## Forensics / memory / pcap
- `pcap_summary` for the conversation map; `pcap_tls` for handshake
  details; carve transferred files via `shell_run`
  (`tshark -r f.pcap --export-objects http,outdir`).
- Logs: `log_analyze` before manual grep; `ioc_extract` for the
  artifact set (IPs/domains/hashes) — that list is usually the answer
  key for "who was compromised".
- Memory dumps: `strings_extract` + `grep_files` for flags/keys;
  `credential_exposed` on the dump for creds; volatility via
  `shell_run` if installed.

## Crypto pwn
- Identify: `crypto_identify` (cipher family), `hash_identify`/
  `hash_lookup` (hashes), `entropy_scan` (random vs encrypted).
- Classical ciphers: decode, then crib-drag via `shell_run`.
- RSA with small/public factors: `shell_run` with python
  (`sympy.factorint` or RsaCtfTool if installed); e=3 cube-root attacks
  are a two-line python check.
- ECB/IV reuse: `crypto_identify` flags mode hints; the attack is a
  local script — align blocks, XOR/shift, verify by re-encrypting.
- Hash cracking: `hash_crack` (hashcat/john, dictionary) — attach the
  dump + a `wl:` list; rules/masks beyond dictionary are a `shell_run`
  hashcat call with the same potfile.

## Flags, reporting, hygiene
- When the flag is found: state it plainly, and note the technique
  that produced it (useful for write-ups and for the user's learning).
- Keep a running "tried / worked / dead-end" list via `todo_write`;
  CTF progress dies in the replay loop more than in any single trick.
- Artifacts (pcaps, dumps, decoded files) stay in the task workdir;
  reference by task id in the summary instead of pasting blobs.
- Scope note for CTF-ish targets that are actually live third-party
  services: the scope guard applies the same as any target — if the
  "CTF" is a real host the user does not control, treat it as out of
  scope until the user says otherwise.
