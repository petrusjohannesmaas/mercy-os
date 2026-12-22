# Mercy Registry MVP: product requirements

15 December 2026 · @PJ

## Overview and goals

The Mercy Registry MVP is a small Go service that stores and serves versioned artifacts using the OCI Distribution Spec. With it, the Mercy Base ISO can be pushed from a dev machine and pulled by any machine on the LAN.

Mercy Registry is changing from an agent list into the one store for every artifact the framework uses: images, applications, agents and docs. This MVP builds the storage core and everything the OCI standard asks of it, including delete and clean-up. Approval, roles and audit come later, as a layer on top.

Like the rest of Mercy OS, the MVP is experimental. It holds test data only and is not for production use.

**Goals**

1. Push an artifact of any type with `oras push`: an ISO, a binary, a document or a container image, up to at least 1.5 GB.
2. Pull it back from another machine on the LAN with `oras pull`, byte for byte identical.
3. Follow the OCI Distribution Spec closely enough that standard clients (`oras`, `skopeo`, `podman`) work with no changes.
4. Show what the registry holds on a simple, read-only web page: repositories, versions and files.
5. Run as a single Go binary under systemd on a temporary VM.
6. Delete old versions and get the disk space back.
7. Keep the code small and readable, because the project is for learning as much as for use.

## Non-goals

The MVP leaves these out on purpose. Each is a later milestone, not a gap in the design.

- **Governance layer:** approval status, permitted roles, enabled or disabled artifacts.
- **Identity provider login:** no single sign-on or per-user accounts (see Security for the MVP).
- **Signing and verification** with cosign or notation. The registry stores and lists signatures, but does not check them.
- **Locking release tags.** A tag can be moved for now. Refusing to move a release tag is planned for later.
- **Changing things from the web interface**: no uploads, deletes or search in the browser. The web interface only shows what is there.
- **TLS:** the MVP serves plain HTTP on a trusted LAN.
- **High availability, replication, quotas** or mirroring of other registries.
- **Docker-specific manifest formats.** Only OCI manifest and index formats are accepted.

## Users and the MVP scenario

The MVP serves one developer on a home lab LAN. Only the dev machine writes to the registry; the Proxmox host and any browser on the LAN only read.

*Diagram: The dev machine pushes; everything else on the LAN only reads (LAN set-up · 1 writer, 2 readers)*

Artifacts flow one way: built on the dev machine, stored on the registry VM, then pulled or viewed from anywhere on the LAN.

**Users**

- **Developer (publisher):** builds artifacts on the dev machine and pushes them with a password. The only user who can write.
- **Proxmox host (consumer):** pulls ISOs into its ISO storage to boot test VMs. It's scripted and needs no password.
- **Anyone on the LAN (viewer):** browses the web interface to see what's stored and download files.

**The scenario the MVP must support**

The Mercy Base ISO is the example here, and any other file works the same way. The prototype is tested with a generated 1.5 GB file.

1. The developer builds `mercy-base-0.1.0.iso` on the dev machine.
2. They push it to `registry.lan:5000/mercy/base:0.1.0`.
3. They open the web interface and see `mercy/base` with tag `0.1.0`, its file name and size.
4. On the Proxmox host, a script pulls `mercy/base:0.1.0` and boots a test VM from it.

## Functional requirements

The registry implements all four parts of the [OCI Distribution Spec](https://github.com/opencontainers/distribution-spec/blob/main/spec.md): pull, push, content discovery and content management. A path outside the spec returns `404`, and a method a path does not support returns `405`.

### Endpoints

| Method | Path | What it does | Priority |
| --- | --- | --- | --- |
| GET | `/v2/` | Confirms the server is a registry: `200` with `Docker-Distribution-API-Version: registry/2.0` | Must |
| HEAD, GET | `/v2/<name>/blobs/<digest>` | Checks for or downloads a blob, with `Range` support so large downloads can resume | Must |
| HEAD, GET | `/v2/<name>/manifests/<reference>` | Checks for or downloads a manifest by tag or digest | Must |
| POST | `/v2/<name>/blobs/uploads/` | Starts an upload session and returns its `Location` | Must |
| PATCH | `/v2/<name>/blobs/uploads/<session>` | Appends a chunk to an upload | Must |
| PUT | `/v2/<name>/blobs/uploads/<session>?digest=<digest>` | Finishes an upload; the registry checks the digest before storing | Must |
| PUT | `/v2/<name>/manifests/<reference>` | Stores a manifest and, if the reference is a tag, points the tag at it | Must |
| GET | `/v2/<name>/tags/list` | Lists a repository's tags, with `n` and `last` for paging | Must |
| POST | `/v2/<name>/blobs/uploads/?digest=<digest>` | Uploads a whole blob in one request | Should |
| GET | `/v2/<name>/blobs/uploads/<session>` | Reports how much of an upload has arrived, so a client can resume | Should |
| DELETE | `/v2/<name>/blobs/uploads/<session>` | Cancels an upload and removes its data | Should |
| POST | `/v2/<name>/blobs/uploads/?mount=<digest>&from=<other>` | Adds a blob another repository already has, without uploading it again | Should |
| DELETE | `/v2/<name>/manifests/<reference>` | Deletes a tag, or a manifest and every tag that points at it | Must |
| DELETE | `/v2/<name>/blobs/<digest>` | Removes a blob from a repository | Must |
| GET | `/v2/<name>/referrers/<digest>` | Lists the artifacts attached to a manifest, such as signatures and SBOMs | Should |

### Rules

- **Names:** repository names may contain slashes (`mercy/base`) and must match the spec's pattern `[a-z0-9]+((\.|_|__|-+)[a-z0-9]+)*(\/[a-z0-9]+((\.|_|__|-+)[a-z0-9]+)*)*`. Tags must match `[a-zA-Z0-9_][a-zA-Z0-9._-]{0,127}`.
- **Digests:** `sha256` and `sha512` are accepted. Any other algorithm is rejected with `400 DIGEST_INVALID`.
- **Upload integrity:** the registry hashes data as it arrives. If the final hash differs from the client's `digest`, nothing is stored and the reply is `400 DIGEST_INVALID`.
- **Manifests:** accepted only as OCI image manifests (`application/vnd.oci.image.manifest.v1+json`) or indexes (`application/vnd.oci.image.index.v1+json`), up to 4 MiB. Everything a manifest references must already exist in that repository, or the reply is `400 MANIFEST_BLOB_UNKNOWN`. The spec makes two exceptions: a `subject` may be missing, and so may layers marked as non-distributable. A manifest pushed by digest must hash to that digest.
- **Mounting:** the client must name the source repository with `from`. Without it the registry starts a normal upload, so nobody can use a digest to find out what other repositories hold.
- **Artifacts:** the `artifactType` field and the empty config descriptor (`application/vnd.oci.empty.v1+json`) are accepted, because `oras` uses them for non-image files such as the ISO.
- **Responses:** blob and manifest responses carry `Docker-Content-Digest` and `Content-Length`. A manifest is served with the media type it was stored with.
- **Errors:** every error uses the spec's JSON body, `{"errors":[{"code":"…","message":"…"}]}`, with the spec's codes (`BLOB_UNKNOWN`, `BLOB_UPLOAD_UNKNOWN`, `MANIFEST_UNKNOWN`, `NAME_INVALID`, `NAME_UNKNOWN` and so on). The one exception is a `Range` that a download can't satisfy, where Go's own file server answers with plain text.

### Web interface

The same binary serves a simple, read-only web interface at `/ui/` (with `/` redirecting there), so anyone on the LAN can see what the registry holds in a browser.

| Page | What it shows | Priority |
| --- | --- | --- |
| Repositories (`/ui/`) | Every repository with its number of tags, total size and when it last changed, plus disk space used and free | Must |
| Repository (`/ui/r/<name>`) | Each tag with its short digest, artifact type, size and push time, newest first | Must |
| Artifact (`/ui/r/<name>:<tag>` or `/ui/r/<name>@<digest>`) | Full digest, media type, artifact type, annotations and each file it contains (name, media type, size), plus a ready-to-copy `oras pull` command | Must |
| File download (`/ui/download/<name>@<manifest digest>/<file digest>`) | Downloads one file with its original name, so a person can grab an ISO without `oras` | Should |

- **Addresses:** names contain slashes, so `/ui/r/mercy/base` could mean the repository `mercy/base` or the tag `base` in `mercy`. A colon or an `@` before the version removes the doubt, and matches what `oras` uses.
- **Look:** plain and minimal, with the Mercy OS site's background and accent colours.
- **Built in:** pages are rendered on the server with Go's `html/template`. Templates, one small CSS file, the logo and the fonts are compiled into the binary with `embed`. No JavaScript framework, no build step and no extra dependencies.
- **Read-only:** the interface has no forms and changes nothing. It reads through the same `Store` interface as the API.
- **Listing repositories:** the OCI spec has no standard endpoint for this, so the interface lists the storage's `repositories/` folder directly through the `Store`.
- **File names:** taken from the `org.opencontainers.image.title` annotation that `oras push` adds to each file.
- **Push time:** taken from when the tag file was last written.
- **Access:** open on the LAN, like other reads. All output is escaped by `html/template`, so names and annotations can't inject markup.

### Naming conventions

The registry stores any artifact type without checking it. Mercy uses these conventions so artifacts are easy to tell apart, and the later governance layer can rely on them.

| Artifact | Repository | Artifact type |
| --- | --- | --- |
| Mercy Base image | `mercy/base` | `application/vnd.mercy.base.iso` |
| Application | `mercy/apps/<name>` | `application/vnd.mercy.app` |
| Agent | `mercy/agents/<name>` | `application/vnd.mercy.agent` |
| Framework doc | `mercy/docs/<name>` | `application/vnd.mercy.doc` |

Tags are versions such as `0.1.0`. A tag can be moved to a new manifest, but releases should never be retagged once published.

## Storage design

All data lives in plain files under one directory, `/var/lib/mercy-registry`. Every file's bytes are stored once, named by their SHA-256 digest. Each repository holds small link files that say which blobs, manifests and tags belong to it.

```
/var/lib/mercy-registry/
  lock                                    held by the one process using this directory
  blobs/sha256/<first 2 hex>/<digest>     the bytes, stored once (manifests too)
  uploads/<session id>/data               uploads in progress
  uploads/<session id>/repository         the repository the upload belongs to
  repositories/<name>/
    _blobs/sha256/<digest>                empty file: this blob belongs to the repo
    _manifests/sha256/<digest>            holds the manifest's media type
    _tags/<tag>                           holds the digest the tag points to
```

Blobs with a `sha512` digest go in matching `sha512` folders.

- **Shared bytes, scoped access:** a blob is stored once even if several repositories use it. A repository can only serve blobs it has a link for, so pulling `mercy/apps/x` never exposes a blob that was only pushed to `mercy/base`.
- **No name clashes:** the `_blobs`, `_manifests` and `_tags` folders start with an underscore. A valid repository name component never does, so they can't collide with a nested repository such as `mercy/agents/helper`.
- **Path safety:** names and tags are checked against the spec's patterns before any path is built, so a request can never reach outside the storage directory.
- **Atomic writes:** an upload is written into `uploads/`, verified, then moved into `blobs/` with a single rename on the same filesystem. Tag files are written to a temporary file and renamed in place. A crash can leave a half-finished upload, but never a half-written blob or tag.
- **Write order:** a manifest PUT stores the manifest, then its link, then the tag. A reader never sees a tag that points at something missing.
- **Running hash:** each upload session keeps its SHA-256 state in memory, so chunks are hashed as they arrive. If the service restarts mid-upload, the registry re-reads the partial file to rebuild the hash.
- **Concurrency:** blobs never change after they're written, so they need no locking. Every other change takes one lock for the whole store. These changes are tiny file writes, so one lock is enough. Upload data is written outside it.
- **Abandoned uploads:** sessions untouched for 24 hours are deleted at start-up and once an hour after that.
- **Deleting:** a delete removes links and tags, not bytes. A blob or manifest that another manifest in the repository still needs can't be deleted, so a tag never points at something broken.
- **Clean-up:** the same hourly job removes blobs that no manifest uses, then the bytes that no repository links to. Blobs uploaded in the last 24 hours are left alone, because their manifest may still be on its way. If any manifest can't be read, the job stops and deletes nothing, and a delete in that repository is refused.
- **Repair:** pushing a file again replaces the stored copy, so a damaged one can be fixed by a new push.
- **Untagged versions:** moving a tag leaves the old version stored and pullable by digest. `mercy-registry gc --untagged` removes such versions. It is never automatic, and needs the service stopped.

The layout is deliberately not the OCI image layout format. One layout per repository would store shared blobs more than once, and a single layout for everything can't keep repositories apart.

## Non-functional requirements

The registry is one Go binary, `mercy-registry`, built mostly on the standard library and small enough to read end to end.

### Language and build

- **Go version:** the Go that ships with Debian 13 Trixie (1.24) or newer.
- **Static binary:** built with `CGO_ENABLED=0`, so it copies to the VM and runs with no extra libraries.
- **Dependencies:** `net/http`, `log/slog` and `crypto/sha256` from the standard library. Outside it, only [`opencontainers/go-digest`](https://github.com/opencontainers/go-digest) and [`opencontainers/image-spec`](https://github.com/opencontainers/image-spec) for digest parsing and manifest types, and `golang.org/x/crypto/bcrypt` for passwords. Anything more needs a reason written down.
- **Routing:** a small hand-written router. Repository names contain slashes, so the router finds the last `/manifests/`, `/blobs/`, `/blobs/uploads/`, `/referrers/` or `/tags/list` in the path and treats everything before it as the name. Go's built-in route patterns can't express that.

### Suggested code layout

```
cmd/mercy-registry/main.go     flags, start-up, graceful shutdown
internal/api/                  router, handlers, spec error responses
internal/storage/              filesystem store, uploads, links, tags
internal/storage/storage.go    the Store interface the handlers use
internal/ui/                   web pages, embedded templates and CSS
```

The API handlers and the web interface talk to storage only through a `Store` interface. A later governance layer, or a different storage backend, can then slot in without touching the HTTP code.

### Behaviour

- **Streaming:** uploads are copied straight to disk while being hashed. Downloads use `http.ServeContent`, which also gives `HEAD` and `Range` support. Memory use stays under 100 MB during a 1.5 GB push.
- **Speed:** pushing a 1.5 GB ISO over a gigabit LAN finishes in under a minute.
- **Configuration:** command-line flags, each with an environment variable override: `--listen` (default `:5000`), `--root` (default `/var/lib/mercy-registry`), `--credentials` (path to the push credentials file), `--max-upload` and `--min-free`. Without a credentials file the registry is read-only.
- **Logging:** structured JSON logs to stdout with `log/slog`, collected by journald. Each request logs time, client address, user, method, repository, reference or digest, status, bytes sent and received, and duration. These records are the first step towards Mercy Logs.
- **Shutdown:** on `SIGTERM` the registry stops accepting connections and gives in-flight requests up to 30 seconds to finish.

### Testing

- Handler tests with `net/http/httptest` for every endpoint and error code.
- The [OCI distribution-spec conformance tests](https://github.com/opencontainers/distribution-spec/tree/main/conformance) run against a live instance, covering all four parts of the spec. Anonymous mounting is switched off in the suite, because the registry refuses it on purpose.
- An end-to-end script that pushes, pulls and compares a large file with `oras`.

## Deployment

The registry runs as a systemd service on a temporary Debian 13 VM in Proxmox, reachable on the LAN at a fixed address, for example `registry.lan:5000`.

### The VM

| Setting | Value |
| --- | --- |
| OS | Debian 13 Trixie, minimal install, no desktop |
| CPU and memory | 2 vCPU, 2 GB RAM |
| System disk | 8 GB |
| Data disk | 32 GB, mounted at `/var/lib/mercy-registry` |
| Network | Fixed IP (static or a DHCP reservation) and a LAN DNS name |
| Firewall | nftables: port 5000 open to the LAN subnet only, SSH for administration |

Keeping the data on its own disk means the VM can be rebuilt without losing artifacts, and the disk can be resized as ISOs pile up.

### The service

The binary goes to `/usr/local/bin/mercy-registry`. It runs as a dedicated system user, `mercy-registry`, with no login shell. The unit file is `/etc/systemd/system/mercy-registry.service`:

```
[Unit]
Description=Mercy Registry
After=network-online.target
Wants=network-online.target

[Service]
User=mercy-registry
ExecStart=/usr/local/bin/mercy-registry --listen :5000 --root /var/lib/mercy-registry --credentials /etc/mercy-registry/credentials
StateDirectory=mercy-registry
Restart=on-failure
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes

[Install]
WantedBy=multi-user.target
```

`ProtectSystem=strict` makes the whole filesystem read-only to the service, except its state directory. The credentials file is owned by `root:mercy-registry` with mode `0640`.

### Day-to-day use

1. **Deploy a new build:** `make deploy` on the dev machine builds the binary, copies it to the VM and runs `systemctl restart mercy-registry`.
2. **Log in once:** `oras login --plain-http registry.lan:5000 -u <user>`.
3. **Push the ISO from the dev machine:**

```
oras push --plain-http registry.lan:5000/mercy/base:0.1.0 \
  --artifact-type application/vnd.mercy.base.iso \
  mercy-base-0.1.0.iso:application/x-iso9660-image
```

4. **Pull it on the Proxmox host, straight into ISO storage:** `oras pull --plain-http registry.lan:5000/mercy/base:0.1.0 -o /var/lib/vz/template/iso/`.
5. **Check the service:** `systemctl status mercy-registry`, and `journalctl -u mercy-registry -o cat` for the JSON request logs.

## Security for the MVP

The MVP assumes a trusted home or lab LAN and test data only. It protects against accidents and casual misuse, not a determined attacker.

- **Writes need a password:** every `POST`, `PATCH`, `PUT` and `DELETE` requires HTTP Basic auth. Users and bcrypt password hashes live in the credentials file, one `user:hash` per line. Passwords should never be stored with a fast hash, which is why bcrypt is worth a dependency. `mercy-registry hash-password <user>` prints a line for this file.
- **Reads are open on the LAN:** `GET` and `HEAD` need no login, so the Proxmox host can pull without credentials. A failed login returns `401` with `WWW-Authenticate: Basic realm="mercy-registry"`, which `oras` understands.
- **Logging in checks nothing yet:** `GET /v2/` is open, so `oras login` succeeds even with a wrong password. The first push is what fails.
- **Plain HTTP:** passwords cross the LAN unencrypted. Use a password that isn't used anywhere else. Adding TLS is the first security follow-up.
- **Integrity checks:** the registry checks every digest on upload, and `oras` checks them again on pull. A corrupted or tampered file can't pass silently.
- **Resource limits:** uploads larger than a configurable maximum (default 4 GiB) are refused. Pushes are refused with a clear error when free disk space drops below 2 GiB. The server sets `ReadHeaderTimeout` so slow or stuck connections can't tie it up.
- **No secrets in logs:** the `Authorization` header and passwords are never logged.
- **LAN only:** no port forwarding or public exposure. The nftables rule limits port 5000 to the LAN subnet.

## Acceptance criteria

The MVP is done when every check below passes on the deployed VM, not only on the dev machine. The prototype is checked on the dev machine first, with a generated 1.5 GB file in place of the ISO.

**Push and pull**

- [ ] `oras push` of the Mercy Base ISO (about 1.5 GB) from the dev machine succeeds in under a minute over the gigabit LAN.
- [ ] `oras pull` on the Proxmox host produces a file whose `sha256sum` matches the original.
- [ ] The registry's memory stays under 100 MB during that push.
- [ ] `skopeo` or `podman` can push and pull a small container image, which shows standard clients work unchanged.

**Correctness and safety**

- [ ] An upload whose data doesn't match its digest is refused with `400 DIGEST_INVALID`, and nothing is stored.
- [ ] A push without credentials gets `401`. The same push with valid credentials succeeds.
- [ ] A repository name containing `..` or other invalid characters is refused with `NAME_INVALID`.
- [ ] Stopping the service halfway through an upload leaves no partial blob in `blobs/`, and a fresh push afterwards succeeds.
- [ ] After restarting the service and rebooting the VM, every tag is still listed and pullable.
- [ ] The OCI conformance tests for all four parts of the spec pass.
- [ ] Deleting a version and running the clean-up frees its disk space, and other versions still pull correctly.

**Web interface**

- [ ] From another machine on the LAN, `http://registry.lan:5000/` shows `mercy/base` with its tag `0.1.0`.
- [ ] The artifact page lists the ISO with its file name, media type and correct size.
- [ ] The download link saves the ISO under its original name, and its checksum matches the original.

## Milestones

Seven milestones, each ending in something you can run and check. There are no dates: the project moves at its own pace. Each one is a natural point for a journal entry.

1. **Skeleton.** Go module, router, spec error responses, JSON logging, flags and graceful shutdown. The VM is set up with the systemd unit and firewall. Done when `curl http://registry.lan:5000/v2/` returns `200` from the dev machine.
2. **Pull.** The storage layout, blob and manifest `GET`/`HEAD`, and tag listing. Test data is written straight into storage by a test helper, because push doesn't exist yet. Done when the conformance pull tests pass.
3. **Push.** Upload sessions (`POST`, `PATCH`, `PUT`), manifest `PUT`, digest checks, atomic writes and password-protected writes. Done when `oras push` and `oras pull` of a small file work, and the conformance push tests pass.
4. **Large files and recovery.** Push the real ISO. Check memory use, restarting mid-upload, clean-up of abandoned uploads, and the size and disk-space limits. Done when the Push and pull and Correctness and safety criteria pass.
5. **Delete, clean-up and referrers.** Delete tags, manifests and blobs, reclaim the space, mount blobs and list attached artifacts. Done when the full conformance suite passes.
6. **Web interface.** The repositories, repository and artifact pages, then the file download. Done when the Web interface criteria pass.
7. **Ship it.** Run every acceptance check on the VM, tag `v0.1.0` of the registry, and write the journal entry.

## Open questions and future work

### Open questions

- [ ] For TLS later: a self-signed certificate, a small internal certificate authority, or a public certificate through a DNS challenge?
- [ ] Does GitHub Releases stay as a public mirror for Mercy Base ISOs once the registry exists?
- [ ] Should reads also need a login once the registry holds anything that isn't public?

### Decisions

- The code lives in the `registry/` folder of the `mercy-os` repository. (15 December 2026)
- Tags can be moved for now. Refusing to move a release tag comes later. (15 December 2026)
- Delete, clean-up, the referrers API, mounting and sha512 moved into the MVP, so the full conformance suite can run. (15 December 2026)

### After the MVP

Roughly in order. Each builds on the one before.

1. **TLS**, so passwords and artifacts no longer cross the LAN in the clear.
2. **Locked release tags**, so a published version can't be replaced by mistake.
3. **Signing**, to verify the signatures attached to an artifact with cosign.
4. **Identity provider login**, replacing the credentials file with the company's own sign-in.
5. **Governance layer:** approval status, permitted roles and enabled or disabled artifacts. This is what makes it Mercy Registry, not just a registry.
6. **Audit events to Mercy Logs** for every push, pull and approval.
7. **Search** in the web interface.

