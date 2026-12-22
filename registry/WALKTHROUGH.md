# How the registry was built

This explains the registry in the order it was built, and why each choice was made. Read it with the code open. It takes about 20 minutes.

## The one idea behind it

A registry is a file store where a file's name is the hash of its contents. Four words cover nearly everything:

- **Digest:** the hash of some bytes, such as `sha256:71fc...`. If one byte changes, so does the digest.
- **Blob:** any file, stored under its digest.
- **Manifest:** a small JSON file that lists the blobs making up one version of something. It has a digest too.
- **Tag:** a readable name, such as `0.1.0`, that points at a manifest's digest.

A push sends the blobs, then the manifest, then names it with a tag. A pull goes the other way. Every client can check what it received by hashing it again.

## The parts

```
cmd/mercy-registry/    starts the program: flags, the hourly clean-up, the extra commands
internal/api/          turns HTTP requests into calls on the store
internal/ui/           the web pages, also built on the store
internal/storage/      the files on disk
```

`api` and `ui` never touch a file. They only use the `Store` interface in `internal/storage/storage.go`, and that is the best file to read first. Approvals and roles can later go between the API and the store without changing either.

## Step 1: agree on the interface

The `Store` interface came first, before any code behind it. It lists everything the registry can do with an artifact in about 15 functions, along with every error that can come back. With that fixed, the API and the web pages could be built at the same time.

## Step 2: put files on disk

Code: `fs.go`, `names.go`, `blobs.go`.

There is no database. Each blob is one file in `blobs/`, and each repository has small link files saying which blobs, manifests and tags are its own. Two repositories can share one blob without storing it twice, and you can look at all of it with `ls` and `cat`.

Two rules keep it safe:

- **Check names before using them.** `names.go` holds the patterns from the OCI spec. A name with `..` in it never gets as far as a file path.
- **Never write a file in place.** `writeFile` writes a temporary file and renames it. A rename either happens or it doesn't, so a crash can't leave half a file under a real name.

## Step 3: accept uploads

Code: `uploads.go`, the hardest part.

An upload is a session: start it, send the data in one or more chunks, then finish it by stating the digest. Data goes straight to disk and is hashed on the way, so a 1.5 GB file needs about 14 MB of memory.

The hash lives in memory and the data on disk, so the two could disagree after a crash or a dropped connection. The rule is that the file is always right. If anything goes wrong, the registry forgets the hash and works it out again by reading the file. That one rule is also what lets an upload resume after a restart.

When the upload finishes, the digest must match. Only then does the file move into `blobs/`.

## Step 4: accept manifests

Code: `manifests.go`.

A manifest is refused if it lists something the repository doesn't have. It is then written in a fixed order: the bytes, the link, the tag. Anyone reading at that moment sees either the old version or the complete new one.

## Step 5: delete and clean up

Code: `gc.go`.

Deleting only removes links, because another repository may share the bytes. A separate clean-up frees the space:

1. Read every manifest in every repository.
2. Drop links to blobs that no manifest uses.
3. Delete bytes that nothing links to.

This is the only code that destroys data, so it is cautious. If one manifest can't be read, it stops before deleting anything. It leaves recent uploads alone, because blobs arrive before the manifest that lists them. One lock stops it running while a push is being saved.

## Step 6: speak HTTP

Code: `internal/api/`. Start with `route.go`, then `uploads.go`.

With the store doing the work, each handler is short: read the request, call the store, set the headers the spec asks for. Two things are unusual:

- **Our own router.** Repository names contain slashes, so `/v2/mercy/base/manifests/0.1.0` has to be read from the end. Go's router also redirects paths containing `..`, and we want to refuse them.
- **One table of errors.** `errors.go` maps each store error to a status and a code. No handler decides that for itself.

Reading is open, and everything else needs a password (`auth.go`). `GET /v2/` also says that passwords exist, although it doesn't ask for one. `skopeo` never sends its password unless it sees that.

## Step 7: web pages

Code: `internal/ui/`.

These are plain HTML templates, one CSS file, the Mercy OS logo and the IBM Plex fonts the website uses, all built into the program. There is no JavaScript. File names and notes in an artifact come from whoever pushed it, so Go's templates escape them, and a strict browser policy blocks scripts as a second defence.

## Step 8: prove it

- **The official OCI suite**, 980 tests that know nothing about this code.
- **`scripts/e2e.sh`**, which uses the real `oras` to push, restart, pull, compare, delete and clean up.
- **By hand, once:** killing the registry in the middle of an upload and resuming it, and pushing a real container image with `skopeo`.

Then two reviewers read the code looking for mistakes, and found some that every test had missed. Two are worth knowing about:

- **Pushing a file again did not repair a damaged copy.** The registry saw a file with the right name and threw the good upload away. It now always replaces the file.
- **A delete could go through when a manifest was unreadable.** The check for "does anything still use this?" skipped manifests it couldn't read. Now it refuses.

Both came from trusting that what is on disk is fine. `damage_test.go` breaks files on purpose to keep them fixed.

## Follow one push

`oras push localhost:5080/mercy/base:0.1.0 my.iso` does this:

1. `HEAD` requests ask which files the registry already has, so `oras` can skip them. (`serveBlob`)
2. `POST /v2/mercy/base/blobs/uploads/` gets a `401`, because it had no password. `oras` tries again with one. (`auth.go`)
3. The registry creates a session and answers with its address. (`startUpload`, then `StartUpload`)
4. `PUT` to that address sends the ISO and its digest. (`finishUpload`, then `AppendUpload` and `FinishUpload`)
5. `PUT /v2/mercy/base/manifests/0.1.0` sends the manifest. (`putManifest`, then `PutManifest`)

To watch it happen, run `make run`, push something, and look at the log lines. Then look in `data/store`.

## Good first changes

- Refuse to move a tag that looks like a release, such as `0.1.0`. It belongs in `PutManifest`.
- Show versions without a tag on the repository page. The `Store` interface needs a new function for it.
