OpenSSH interop fixtures for pkg/updatesig (AC-25).

Generated with: OpenSSH_10.5p1, LibreSSL 3.3.6 (ssh-keygen)
Commands:
  ssh-keygen -q -t ecdsa -b 384 -N "" -C "ze-fixture-ecdsa-p384" -f ecdsa-p384
  ssh-keygen -q -t ed25519 -N "" -C "ze-fixture-ed25519" -f ed25519
  ssh-keygen -q -t rsa -b 2048 -N "" -C "ze-fixture-rsa" -f rsa
  ssh-keygen -q -t ecdsa -b 256 -N "" -C "ze-fixture-ecdsa" -f ecdsa
  ssh-keygen -Y sign -f ecdsa-p384 -n ze-update@ze-software.net binary-statement.json
  ssh-keygen -Y sign -f ecdsa-p384 -n ze-image@ze-software.net image-statement.json
  ssh-keygen -Y sign -f ed25519 -n ze-update@ze-software.net binary-statement.json
  ssh-keygen -Y sign -f ed25519 -n ze-image@ze-software.net image-statement.json
  ssh-keygen -Y sign -f rsa -n ze-update@ze-software.net binary-statement.json
  ssh-keygen -Y sign -f ecdsa -n ze-update@ze-software.net binary-statement.json

Private keys were generated in a disposable scratch directory and deleted; only
public keys, statements, and detached SSHSIG files are committed.
