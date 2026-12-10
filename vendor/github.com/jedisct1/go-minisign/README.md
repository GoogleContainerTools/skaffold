# go-minisign

A Go library to verify and create [Minisign](https://jedisct1.github.io/minisign/) signatures.

Both kinds of keys are supported:

- Ed25519 keys, which every version of minisign can use.
- SLH-DSA keys (SLH-DSA-SHA2-128s, a post-quantum signature scheme standardized in FIPS 205), introduced in minisign 2.
  Their signatures are usually saved with a `.minisig2` extension.

The algorithm comes from the keys and signatures themselves, so the same code works with both.

## Verifying a signature

```go
pk, err := minisign.NewPublicKeyFromFile("minisign2.pub")
if err != nil {
	return err
}
sig, err := minisign.NewSignatureFromFile("file.tar.gz.minisig2")
if err != nil {
	return err
}
if _, err := pk.VerifyFromFile("file.tar.gz", sig); err != nil {
	return err
}
fmt.Println(sig.TrustedComment)
```

`VerifyFromFile` streams the file instead of loading it into memory, unless the signature is a legacy one.

Keys and signatures have a `SignatureDefaultExtension()` method, that returns the usual extension of the signature file: `.minisig2` or `.minisig`.

## Signing

```go
sk, err := minisign.NewPrivateKeyFromFile("minisign2.key")
if err != nil {
	return err
}
if err := sk.Decrypt(password); err != nil {
	return err
}
defer sk.Wipe()
sig, err := sk.SignFile("file.tar.gz", minisign.SignOptions{Hashed: true})
if err != nil {
	return err
}
err = os.WriteFile("file.tar.gz.minisig2", sig.Encode(), 0o644)
```

Key pairs can be created with the minisign command-line tool.
`minisign -G` creates an SLH-DSA key pair with minisign 2, and `minisign -G -E` an Ed25519 one.

SLH-DSA signatures are 7856 bytes long, and signing takes about 0.2 seconds on an Apple M4.
Verifying them is still fast, about 0.1 milliseconds.

## Upgrading from earlier versions

`Signature.Signature` is now a byte slice instead of a `[64]byte` array, because SLH-DSA signatures are much larger.
Copying a `Signature` value doesn't copy the signature bytes anymore.
