# Mercy Registry

A small registry for versioned files, written in Go. It follows the [OCI Distribution Spec](https://github.com/opencontainers/distribution-spec/blob/main/spec.md), so `oras`, `skopeo` and `podman` can push to it and pull from it.

This is a prototype, for test data on a trusted network. It serves plain HTTP, so passwords cross the network unencrypted.

- [PRD.md](PRD.md) has the requirements and the decisions.
- [WALKTHROUGH.md](WALKTHROUGH.md) explains how it was built, step by step.

## Try it on your own machine

You need Go 1.24 or newer, and [oras](https://oras.land/docs/installation).

```
make run
```

This starts a registry on `localhost:5080` with the user `dev` and the password `dev`. Its data goes in `data/`. In a second terminal:

```
oras login --plain-http localhost:5080 -u dev -p dev
echo "hello" > hello.txt
oras push --plain-http localhost:5080/mercy/docs/hello:0.1.0 \
  --artifact-type application/vnd.mercy.doc hello.txt:text/plain
oras pull --plain-http localhost:5080/mercy/docs/hello:0.1.0 -o /tmp/hello
```

Then open <http://localhost:5080/>.

`oras login` succeeds even with a wrong password, because reading needs no password. The first push is what fails.

## Commands

| Command | What it does |
| --- | --- |
| `mercy-registry serve` | Runs the registry. This is the default. |
| `mercy-registry hash-password USER` | Reads a password and prints a line for the credentials file |
| `mercy-registry gc` | Frees disk space while the registry is stopped. `--untagged` also removes versions no tag points at. |
| `mercy-registry version` | Prints the version |

| Flag for `serve` | Default | Environment variable |
| --- | --- | --- |
| `--listen` | `:5000` | `MERCY_REGISTRY_LISTEN` |
| `--root` | `/var/lib/mercy-registry` | `MERCY_REGISTRY_ROOT` |
| `--credentials` | none, which makes the registry read-only | `MERCY_REGISTRY_CREDENTIALS` |
| `--max-upload` | `4GiB` | `MERCY_REGISTRY_MAX_UPLOAD` |
| `--min-free` | `2GiB` | `MERCY_REGISTRY_MIN_FREE` |

The registry reads the credentials file when it starts, so restart it after a change.

## Put it on the VM

These steps were used to set up a Debian 13 VM on Proxmox in December 2026. They log in as root with an SSH key. If the VM has no root password, copy your key to root with `sudo` first.

The registry keeps its files in `/var/lib/mercy-registry`. To put them on their own disk, format the disk and mount it there before step 1.

1. Copy the folder over and prepare the machine, as root: `scp -r deploy root@registry.lan:` and then `ssh root@registry.lan sh deploy/setup-vm.sh`.
2. Send the program: `make deploy VM=root@registry.lan`. The same command updates it later.
3. Add a user, on the VM:

   ```
   stty -echo; mercy-registry hash-password pj >> /etc/mercy-registry/credentials; stty echo
   systemctl restart mercy-registry
   ```

   The screen stays blank and shows no prompt. Type the password, press Enter once, then Ctrl-D.
4. Set your own subnet in `deploy/nftables.conf`, copy it to `/etc/nftables.conf` and run `systemctl enable --now nftables`. A wrong subnet locks you out of SSH, so keep the Proxmox console open.

Logs: `journalctl -u mercy-registry -o cat`.

### Open the web page over Tailscale

The firewall lets in only your subnet. To open the web page from other devices on your tailnet, run this on the VM as root:

```
tailscale serve --bg --http=80 http://127.0.0.1:5000
```

The page is then at `http://<VM name>/ui/`. Do not use port 5000 here. Tailscale and the registry would both try to take it, and the registry may fail to start.

## Delete a version and free the space

```
oras manifest delete --plain-http registry.lan:5000/mercy/base:0.1.0
```

The registry removes the version at once, and its hourly clean-up frees the disk space. Files uploaded in the last 24 hours are kept until they are older than that. To free the space now, or to remove versions that lost their tag, stop the service first:

```
systemctl stop mercy-registry
runuser -u mercy-registry -- mercy-registry gc --untagged --grace 0s
systemctl start mercy-registry
```

Without `runuser`, the files it writes would belong to root.

## Tests

| Command | What it checks |
| --- | --- |
| `make test` | Unit tests, with race detection |
| `make e2e` | Real pushes, pulls and deletes with `oras`. `SIZE_MB=1500` tries an ISO-sized file. Set `TMPDIR` to a disk with three times that space. |
| `CONFORMANCE=/path/to/conformance make conformance` | The official OCI suite |

To build the OCI suite:

```
git clone https://github.com/opencontainers/distribution-spec
cd distribution-spec/conformance && go build -o conformance .
```

Results on 15 December 2026, against commit `9727462` of the suite: 980 tests passed and none failed. Two options are switched off because the registry refuses them on purpose:

- Mounting a file without saying which repository it comes from.
- Manifests that list files nobody has pushed.
