---
name: Bug report
about: Something doesn't work or shows a wrong number
labels: bug
---

**What happened, and what did you expect?**

**Version and system**

- `pacenotch --version`:
- OS and version:
- GUI app or terminal:
- Plan (Pro, Max, Ultra, ...):

**Output**

If a number is wrong, paste the output of the line below. It removes `raw`, so it holds no
amounts or account details; it contains no token.

```bash
pacenotch --json | jq 'del(.raw)'
```

Please don't paste your token or the contents of your credentials file.
