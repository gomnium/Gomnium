# VM Sessions and Review Transfers

These human-operated VM notes were moved from the former root helper document.
Keep the workspace, account boundaries, and publishing rules in [AGENTS.md](../../../../AGENTS.md).
Substitute your configured SSH alias where the examples use `gomnium-dev`.

## Start a coding session

These are human-operated instructions for this VM, not general repository
requirements or permission to change an active agent session. From a human
administrator session:

```sh
sudo -iu agent
cd /srv/gomnium
codex --sandbox workspace-write --ask-for-approval never -c 'sandbox_workspace_write.network_access=true'
```

Use the configured workspace sandbox and network policy described in [AGENTS.md](../../../../AGENTS.md).

## Read documentation

Open the root/module README directly in the repository or editor. No preview
server, Python documentation environment or SSH documentation tunnel is needed.

## Generate a review ZIP

The existing user-managed `~/bin/gomnium-zip` helper is separate from repository
tooling. If it is installed and has been reviewed, run it yourself in the VM:

```sh
cd /srv/gomnium
~/bin/gomnium-zip cache registry
```

From the Mac, copy its output to your review directory:

```sh
scp gomnium-dev:/tmp/gomnium-cache-review.zip ~/Downloads/
```

Keep credentials and final review/publishing under the owner's control.
Reading a README never invokes this helper or transfers/publishes files.
