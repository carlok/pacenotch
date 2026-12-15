# Security

## Reporting a problem

Please **don't open a public issue** for a security problem. Use GitHub's private reporting:
the [Security tab](https://github.com/carlok/pacenotch/security) → *Report a vulnerability*
(or go straight to [a new advisory](https://github.com/carlok/pacenotch/security/advisories/new)).

pacenotch is a one-person project, so replies are best effort.

## What is supported

The latest [release](https://github.com/carlok/pacenotch/releases/latest). Fixes go into a
new release; older versions aren't patched.

## What pacenotch does with sensitive things

- **Your Claude token.** It reads Claude Code's stored token (or `PACENOTCH_TOKEN`) and
  sends it only to Anthropic's usage endpoint. It never writes the token anywhere and
  never prints or logs it: the tests check output, errors and files for a canary token.
- **Expired token.** If you allow it (the default in the app, `--refresh-token` in the
  terminal), it runs a tiny `claude -p` request so Claude Code refreshes its own token.
- **History file.** For the delta charts the app keeps `history.jsonl` in its cache folder:
  window percentages and reset times, 8 days at most, readable only by you. Nothing else
  from the response is stored there.
- **Network.** The usage endpoint, and, once a day when the update check is on, GitHub's
  latest-release API. Nothing is downloaded or installed automatically.
- **The local port** is **off by default**. When you turn it on, it listens on `127.0.0.1`
  only, has **no key**, and serves your usage numbers (including the extra-usage money
  fields in `raw`) to any user or program on the same computer. It refuses requests from
  web pages and with a forged `Host`, and never serves the token. On a shared computer,
  leave it off. Details: [The local port](README.md#the-local-port).

## Out of scope

The usage endpoint is Anthropic's and undocumented; problems in it, in Claude Code, or in
the macOS signature policy (the app is signed ad hoc, not notarized) aren't pacenotch
vulnerabilities, though a report is still welcome.
