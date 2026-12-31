# Patched golang.org/x/crypto v0.62.0

A copy of golang.org/x/crypto v0.62.0 (BSD, see LICENSE), used through a `replace` in `go.mod`. It holds only the
packages the apps use, without tests. Changes, marked `kobrish` in the code:

- `ssh/sntrup761.go`, `ssh/internal/sntrup761` (new), `ssh/kex.go`, `ssh/common.go`: the key exchange
  `sntrup761x25519-sha512` (RFC 9941), offered after `mlkem768x25519-sha256`. It is the only post-quantum one that
  OpenSSH 8.5 to 9.8 have (Debian 12, Ubuntu 22.04 and 24.04); without it those connections were classical.
- `ssh/common.go`: ML-DSA host keys are asked for first, not last, then Ed25519 before ECDSA and RSA, as OpenSSH does.

To update x/crypto, which matters for its security fixes: copy the same packages of the new version here (no `_test.go`
files), reapply these changes, raise the version in both `go.mod` files, and run the tests with a real sshd
(`TestOpenSSH` in `pkg/sshx`). Drop the copy once the library has sntrup761 itself.
