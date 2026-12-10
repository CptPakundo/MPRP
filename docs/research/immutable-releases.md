# Immutable releases and this repository's release flow

Read 2026-11-11 against GitHub's "Preventing changes to your releases" and "Immutable releases". The setting has been on
since 2026-12-09.

## Answer
They fit. `release.yml` already uploads every file to a **draft**, the `verify` job checks the draft, and only then runs
`gh release edit "v$VERSION" --draft=false --latest`. That is GitHub's recommended flow for immutable releases. The setting
applies only to releases published after it is on.

## What GitHub says
- Once published, the git tag is fixed to its commit and cannot be moved or deleted while the release exists. The assets
  cannot be modified or deleted. Title, notes and the pre-release and latest flags stay editable.
- Whether assets may be added after publishing is not stated. Assume not. The flow never does it.
- Deleting an immutable release lets you delete its tag, but the tag name can never be reused, not even by a recreated repository.
- A signed release attestation (tag, commit, assets) is created automatically, next to the build provenance attestation
  `release.yml` already makes.

## What changes here
1. **A bad public release cannot be redone under the same version.** While it is a draft, fix, delete the draft and the tag,
   and release again ([maintaining.md](../maintaining.md#releasing)). Once public, a defect means a new version. The
   public-stage checks in `verify-release.ps1` (latest, a real self-update) run after publishing, so a failure there costs a
   version number, not a retag.
2. A re-run of the `release` job on a public release would now fail anyway. The workflow's guard against turning it back into a
   draft is already there.
3. The `verify` job only reads, so it is unaffected.
4. A re-run that finds its draft replaces the draft's files, which is fine because drafts are not locked.
5. Editing the notes of a release published before the setting, while it is on, locks that release for good.

## The switch
The repository belongs to a personal account. In the web page: repository **Settings**, **Releases**, **Enable release
immutability**. Or as the repository admin:

```bash
gh api -X PUT repos/OWNER/REPO/immutable-releases
```

Check the state (it answered `{"enabled":false,"enforced_by_owner":false}` on 2026-11-11):

```bash
gh api repos/OWNER/REPO/immutable-releases
```

Undo, for releases published from then on: `gh api -X DELETE repos/OWNER/REPO/immutable-releases`.
