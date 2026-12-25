---
name: Bug Report
about: A bug report describes an error of Radio-API (not problems with the setup)
title: ''
labels: bug
assignees: kimbtech

---

> [!TIP]
> PHP version: please also see [Troubleshooting](https://github.com/KIMB-technologies/Radio-API/blob/master/Setup.md#troubleshooting).
> Go version: please also see [Troubleshooting](https://github.com/KIMB-technologies/Radio-API/tree/ng-golang#troubleshooting).

**Describe the Bug**  
A clear and concise description of what the bug is.

**To Reproduce**  
Steps to reproduce the behavior:
1. Go to ..., Click on ..., ...
2. Unsuccessful attempts to fix the problem (i.e., troubleshooting)

**Radio Emulator**  
Did you try the [Radio-Emulator](https://github.com/KIMB-technologies/Radio-API/blob/ng-golang/docs/Emulator.md)? Does it reproduce the bug?

**Error Message or Log Files**  
Please add error message and/ or related messages from the log files (make sure to redact your mac, RID, domain, GUI-Code, and any `radio_token`).

**Radio-API Installation**
- PHP version (v1 to v3) or Go version (v0, v4 and higher):
- Version of Radio-API (Go: also full or minimal build):
- Installation mode: Docker or non-Docker
- DNS redirect via: Radio-DNS or Go or ...
- Old(er) or New(er) Radio: XML/old or JSON/new
- Radio vendor: 
- Usage of reverse proxy: yes or no

> [!WARNING]
> If your bug is security-related, please report it [here](https://github.com/KIMB-technologies/Radio-API/security).
> Using this method, a fix can be published before the issue is made public!
