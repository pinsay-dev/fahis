---
topic: signing
title: Signing
---

# Signing

Fahis uses signatures in four places: release artifacts, Apple targets, the Android helper APKs, and worker certificates. This page explains each one and what you must do yourself.

## Release Artifacts

Fahis release manifests are signed with Ed25519. The installers verify that signature before they use a release. A release also comes with `checksums.txt`, but a checksum match alone does not authenticate the publisher; the signature is what does that. The verification keys are embedded in the binary and in the installer templates.

- For the install channels and how to verify a download by hand, see [Installation](installation.md#github-releases-manual-verification).
- For how releases are phased, signed, and locked, see [Release Policy](release-policy.md).

Installers never install SDKs or accept licences for you. See [doctor --fix and SDK Licences](doctor-licenses.md) for the managed Android SDK.

## Apple Targets

- **Simulators need no signing.** WebDriverAgent is built for the simulator without code signing.
- **Physical iPhone and Apple TV need a team ID and a signing identity.** Put them in the target's `apple` object:

```json
"apple": {
  "teamId": "YOUR_TEAM_ID",
  "signingIdentity": "Apple Development: Your Name (YOUR_TEAM_ID)",
  "wdaBundleId": "dev.example.WebDriverAgentRunner"
}
```

Physical Apple devices are **unqualified on hardware** (see [Release Policy](release-policy.md#meaning-of-unqualified-on-hardware) and the [Support Matrix](support-matrix.md)). A configuration that signs correctly does not make a device qualified.

Fahis never accepts Apple agreements for you. You sign in to your own Apple developer account and accept its agreements yourself. For the steps that set up the Apple side, read the "Apple Setup" topic.

## Android Helper APKs

The IME and the demo APKs are signed with a debug key that is generated per checkout. Builds from different checkouts therefore carry different signatures. Release signing is done by the maintainers, not by the build of a checkout.

## Worker Certificates

The certificates that authenticate a remote worker and its controllers are TLS certificates, not artifact signatures. They are made from your own certificate authority. Their creation, placement, and the policy file that names each client are covered in [Remote Workers](workers.md).
