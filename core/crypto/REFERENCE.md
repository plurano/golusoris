<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Reference — core/crypto/

## Key API

| Symbol | Purpose |
| --- | --- |
| `HashPassword(plain)` | argon2id hash with `DefaultPasswordParams`, returns PHC string |
| `HashPasswordWith(plain, *argon2id.Params)` | hash with custom params |
| `VerifyPassword(plain, hash)` | returns `(match, needsRehash, err)` |
| `DefaultPasswordParams` | argon2id defaults (64 MiB, t=3, p=2) at or above the OWASP minimum |
| `Seal(key, plaintext)` | AES-GCM encrypt → `nonce‖ciphertext` |
| `Open(key, sealed)` | AES-GCM decrypt |
| `RandomBytes(n)` | n cryptographically-secure random bytes |
| `SecureToken(n)` | hex-encoded random token (2n chars) over `RandomBytes` |
| `NewPasswordHasher(maxConcurrent)` · `TryHash`/`Hash` | load-shed bounded argon2id; `TryHash` returns `ErrBusy` when saturated |
| `NewEncryptor(key)` · `Seal`/`Open` | fixed-key encryptor (no per-call key) |
| `Module` | fx-provides `*PasswordHasher` (`crypto.hasher.max_concurrent`, default GOMAXPROCS) + `*Encryptor` (`crypto.key`: required hex AES key) |
| `ErrBusy` · `ErrShortCiphertext` | hasher saturated · `Open` input too short |
