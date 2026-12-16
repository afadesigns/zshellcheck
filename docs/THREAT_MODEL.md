# Threat model and assurance case

This document records the assurance argument for ZShellCheck.
It identifies the threat model, the trust boundaries, the secure-design principles in force, and how common implementation weaknesses are countered.
It is the canonical reference for the OpenSSF Best Practices `assurance_case` and `documentation_security` criteria.

## Assets

- The user's working tree of Zsh source files.
  These may be private and unreleased.
- The user's host filesystem.
  ZShellCheck has whatever filesystem rights the invoking process holds.
- The user's terminal output stream.
  Violation reports and SARIF documents are emitted on stdout.
- Release artefacts on `https://github.com/afadesigns/zshellcheck/releases`.
  Tarballs, container images, distro packages, signatures, attestations.

## Adversaries

1. **Malicious Zsh source under analysis.**
   The user runs `zshellcheck path/to/untrusted.zsh`.
   The file may be hostile.
2. **Network attacker on the install path.**
   The user runs `install.sh` or `install.ps1` from `raw.githubusercontent.com`.
3. **Compromised dependency.**
   A Go module pulled at build time has been replaced upstream.
4. **Compromised build runner.**
   GitHub-hosted runner or a transitive action has been tampered with.
5. **Stolen maintainer credential.**
   A signing key or PAT has leaked.

## Trust boundaries

| Boundary | Inside (trusted) | Outside (not trusted) |
| :--- | :--- | :--- |
| Filesystem read | Files the user passed on the CLI | Anything else under `$HOME` |
| Filesystem write | Input paths under `-fix` or `-add-noka`; explicit destinations under `-baseline-write` and `-cpuprofile` | Everything else |
| Network | None at runtime | All network endpoints |
| Process exec | None | All external processes |
| Pull request labels | Metadata from the repository API and label rules from the default branch | Pull request code, artifacts and caches stay outside the job |
| Build pipeline | Reviewed reusable workflows, ephemeral GitHub-hosted runners, pinned action SHAs | Build hooks and dependency code |
| Provenance signing | Isolated workflow with platform-generated provenance | Build job; only validated subject names and SHA-256 digests cross this boundary |
| Release distribution | cosign-verified archives + SHA-256 checksum file | Mirror copies, third-party rehosts |
| POSIX installation | Selected executable, man page, and completion members from the release archive | Other archive members |

`--completions` emits an embedded completion asset to stdout.
It does not execute the asset, read configuration, or scan input paths.
The shell loads the asset only after you install it in `fpath` and initialize completion.
The POSIX installer checks a matching SHA-256 entry when available; it warns and continues when checksum verification is unavailable.
Use the signature-verification procedure in [INSTALL.md](../INSTALL.md#verifying-a-release-manually) before trusting a downloaded archive.

`release-build.yml` builds with restored caches disabled and invokes `release-provenance.yml` on a separate runner.
The signer checks every checksum record and runs no checkout, build hooks, or caller-provided commands.
Its OIDC identity differs from the build job's cosign identity.
The publication job downloads draft assets, checks their digests, and verifies every attested file against the exact signer identity, signer commit, source ref, and source commit.
Only then does it publish the GitHub release.
Archives, packages, archive SBOMs, and checksums are covered; container publication retains separate cosign signing.

## Threat model

| Threat | Mitigation |
| :--- | :--- |
| Hostile Zsh source triggers RCE via parser bug | Parser is recursive-descent over a typed token stream; no `eval`, no `exec`, no shell-out. Fuzz harness runs nightly against the lexer and parser. |
| Hostile input causes infinite loop or memory exhaustion | Parser has bounded recursion. Lexer is single-pass. Fuzz harness exercises pathological inputs. |
| `-fix` corrupts user files | Fixes are byte-exact, idempotent, and context-free per kata. Preview with `-diff` and `-dry-run` before write. Multi-pass cap prevents oscillation. |
| MITM on install script | Install scripts are served over HTTPS. The POSIX installer uses available SHA-256 checksums; signature verification is a separate manual step. |
| Compromised release artefact | Archive signatures and isolated build provenance bind release files to the reviewed workflows. Publication requires matching checksums and verified signer/source identities. |
| Dependency hijack | `go.mod` and `go.sum` pin every direct and transitive module. Dependabot checks for eligible security updates. OSV-Scanner runs on pull requests, main pushes and a daily schedule. |
| Malicious GitHub Action | Every third-party action is pinned to a 40-char commit SHA, never a tag. `actionlint` validates workflow syntax; CodeQL scans every push. |
| Leaked credential | Repository has GitHub Secret Scanning and Push Protection enabled. The trace-hygiene rule blocks credential-shaped patterns at write time. |
| Stolen signing key | Maintainers verify the SSH tag signature and the reviewed commit before publication. The build uses keyless cosign signatures bound to the workflow run. |

## Secure design principles applied

The eight Saltzer/Schroeder principles, ordered as in the original paper, with the project's instance.

1. **Economy of mechanism.**
   A single static binary built from the Go standard library alone — zero third-party dependencies, no plugin host, no network listener.
2. **Fail-safe defaults.**
   `-fix` is opt-in; the default is read-only analysis.
   Severity filter defaults to all-on so dangerous findings cannot be silenced by accident.
3. **Complete mediation.**
   The parser refuses every byte it does not have a grammar rule for.
   No bypass path between lexer and kata registry.
4. **Open design.**
   The MIT-licensed source groups rules by identifier range.
5. **Separation of privilege.**
   A non-author approves the final pull request revision.
   The maintainer verifies the SSH-signed release tag against the reviewed merge commit before pushing it.
   The build uses keyless cosign signatures and an isolated provenance signer.
6. **Least privilege.**
   The binary runs as the invoking user, never escalates.
   The `GITHUB_TOKEN` in workflows uses minimum-necessary scopes per job.
7. **Least common mechanism.**
   Kata state is per-violation; nothing global is mutated during a walk.
8. **Psychological acceptability.**
   The CLI prints actionable messages with file, line, column, and a suggested fix.
   Inline `# noka` directives let users silence one kata without editing config.

A ninth principle from later work — **input validation with allowlists** — applies at every parser branch: the parser only accepts known token patterns and rejects everything else.

## Common implementation weaknesses countered

Mapping against [CWE/SANS Top 25](https://cwe.mitre.org/top25/) and [OWASP Top 10](https://owasp.org/Top10/) for the categories that apply to a CLI static-analysis tool:

| Class | Counter |
| :--- | :--- |
| Injection (CWE-77, CWE-78, CWE-89) | Linter never invokes a shell or external process. No SQL surface. |
| Out-of-bounds read or write (CWE-125, CWE-787) | Go is memory-safe; no `unsafe` imports in project code. |
| Use after free (CWE-416) | Garbage-collected runtime; no manual lifetime management. |
| Path traversal (CWE-22) | The CLI accepts only paths the user passes; relative paths are resolved against the working directory; no symlink chase by default. |
| Deserialisation of untrusted data (CWE-502) | The config parser is a hand-written line reader over a fixed, flat key set; it never instantiates arbitrary types and ignores unknown keys. |
| Insecure dependencies (CWE-1395) | `go.sum` pins every module; OSV-Scanner and Dependabot run continuously. |
| Insufficient logging (CWE-778) | Violations include file, line, column, kata ID, severity, and message; SARIF output preserves the same. |
| Improper certificate validation (CWE-295) | Downloads use HTTPS. Release archives carry cosign signatures for verification using the documented procedure. |
| Insecure defaults (CWE-1188) | `-fix` requires explicit opt-in; `-no-color` is auto-set on non-TTY; severity filter defaults to all. |
| Missing authentication / authorization (CWE-306, CWE-862) | Not applicable; the CLI has no authentication surface. |

## Assurance summary

Threat model documented above.
Trust boundaries enumerated.
Saltzer/Schroeder principles each have a concrete project counter-example.
Common implementation weaknesses each have a concrete counter or an explicit not-applicable.

This document is the canonical assurance case.
Updates to it are required whenever the trust boundaries change — for example, if the linter ever gains a network-fetching feature, the boundaries table must be revised in the same PR.

## Security review log

The project conducts a security review against this assurance case at least every twelve months and after any change that crosses a trust boundary.
Each review re-walks the threats table, the trust boundaries, and the CWE/SANS-Top-25 mapping; updates this document with any new mitigations; and is recorded below with date, scope, and reviewer.

| Date | Scope | Reviewer | Notes |
| :--- | :--- | :--- | :--- |
| 2026-12-16 | Release build inputs. | Andreas Fahl (@afadesigns) | Go, QEMU and Buildx setup explicitly disable workflow cache reuse. The signer consumes only validated checksum subjects. |
| 2026-12-16 | Source and tag signatures. | Andreas Fahl (@afadesigns) | Separate review applies to the final revision. SSH signs annotated release tags. Artifact signing and provenance retain separate identities. |
| 2026-12-16 | Pull request labeling. | Andreas Fahl (@afadesigns) | Only a single matching open pull request against main receives labels. The job checks the source repository, branch and head commit and never checks out pull request code. |
| 2026-12-16 | Go toolchain and installer metadata. | Andreas Fahl (@afadesigns) | CI checks toolchain parity and module freshness. The installer reads the release tag independently of the display name. |
| 2026-09-20 | Release provenance and publication boundary. | Andreas Fahl (@afadesigns) | Provenance signing runs without source checkout or build hooks. Only checksum subjects cross from the build job. File publication requires digest and signer/source identity verification. Container signatures remain separate. |
| 2026-09-19 | Completion export, downloaded support files, and scan failure handling. | Andreas Fahl (@afadesigns) | Completion export uses embedded bytes. The POSIX installer extracts only named support files. Incomplete scans cannot replace baselines. The description of optional POSIX checksum verification matches the installer. |
| 2026-04-26 | Full review against the OpenSSF Best Practices gold criteria. Threat model, trust boundaries, secure-design principles, and CWE/SANS Top 25 mapping re-walked end-to-end. CodeQL, gosec, govulncheck, OSV-Scanner, and golangci-lint clean on `main` at commit `aefcedc`. Fuzz-nightly green. | Andreas Fahl (@afadesigns) | Initial review. No outstanding issues. |

A formal external review may be commissioned once the project crosses adoption thresholds that justify it.
