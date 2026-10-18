# Pull requests

<!--
Keep instructions for the model in plain text: Claude Code strips HTML comments before loading this file. The canonical template is .github/PULL_REQUEST_TEMPLATE.md.
-->

## Authoring

These rules apply to every author, human or AI agent. The description is the reviewer's first, and sometimes only, view of the change.

- **Write for a reviewer with no context.** They have not seen the spec, the chat or the branch history. Lead with the problem and the effect on users or operators, then the change. Do not narrate the diff or list files; describe behavior.
- **Make the description stand on its own.** Links rot, and most readers of this public repository cannot open internal tickets or wiki pages. Put the reasoning in the description itself and use links only as references. Say why this approach was chosen and what its known limitations or downsides are.
- **Keep each PR to one logical change.** Split unrelated fixes, refactors and features into separate PRs. A PR that is one of several for a story says so under **Scope**.
- **Put the why in the commits too.** Squash merges use the commit messages, not the PR description, so the description never reaches git history. Each commit body carries the what and why for its change, per `commit-message-standards.md`.
- **Meet the minimum, add what helps.** The template has five required sections and a set of optional ones. Some optional sections are required when their trigger applies. Short PRs should stay short: a one-line fix can answer each required section in a sentence.
- **Describe test cases, not suites.** Each case is a scenario, its expected result, and its layer (unit, envtest, vcsim, E2E). Pair new-behavior cases with cases showing that existing behavior still works: older API versions, objects created before an upgrade, legacy clients, and components left on older versions during an upgrade.
- **Report verification honestly.** List only what was actually run, and say what was not verified. Never imply that a test, lint run or E2E ran when it did not.
- **Disclose AI use.** Say whether AI was used, how, and what a human reviewed or ran. An AI agent must remind the author that they are responsible for every change in the PR, must not claim a human review that did not happen, and must not add `Co-Authored-By` or similar trailers for itself.
- **Keep the description in sync with the diff.** When later commits add files, drop an approach or change behavior, update the description before asking for review again.
- **Follow the repository's reference rules.** Use `vmop-NNN` for internal tickets and `WIKI page NNN` for wiki pages (see `constitution.md`); no internal links.

## Creating

- **Title**: add one of these icons: ⚠️ (`:warning:`, a major or breaking change), ✨ (`:sparkles:`, feature additions), 🐛 (`:bug:`, patch and bugfixes), 📖 (`:book:`, documentation or proposals), 🌱 (`:seedling:`, minor or other). If the PR is unfinished, prefix the title with `WIP:`.
- **Description**: use the five required sections below, which mirror [`.github/PULL_REQUEST_TEMPLATE.md`](../../.github/PULL_REQUEST_TEMPLATE.md) (change both together). Never delete their headings; write `N/A: <reason>` or `NONE` where one truly does not apply. If you start from that file, delete all of its HTML comments.

````
**What does this PR do, and why is it needed?**

**Which issue(s) is/are addressed by this PR?**

Fixes #

**Testing**

New behavior:
- <scenario and inputs> → <expected result> (<layer>)

Existing behavior (regression and compatibility):
- <scenario and inputs> → <expected result> (<layer>)

How verified:

Not verified:

**AI usage disclosure**

**Does this PR introduce a user-facing change?**

```release-note

```
````

What goes in each required section:

- **What and why**: 2-5 sentences covering the problem or goal, the change at a conceptual level, why this approach, the effect a user or operator sees, and known limitations. For a ⚠️ PR, start with what breaks and what users must do.
- **Issues**: `Fixes #<issue>` closes a GitHub issue on merge. List every `vmop-NNN` and `.sdd/specs/NNN-slug/` task the PR delivers, and related PRs.
- **Testing**: "How verified" lists only what you actually ran (e.g. `make test`, `make lint-go`, E2E on an environment). "Not verified" lists what was not run or only reasoned about (e.g. E2E on a Supervisor, upgrade from a released version); write "Nothing known" only if you mean it.
- **AI usage disclosure**: `NO`, or `YES` plus the tool, what it wrote, and what a human reviewed or ran personally.
- **User-facing change**: put the extended release note in the `release-note` block, including the string `action required` if users must take additional action; write `NONE` if no note is required.

Optional sections go above the release note, and authors may add others:

- **Behavior: before and after** — when behavior changes in a way the summary cannot show in a sentence or two, or a design choice is not obvious. Give a before/after table or bullets, and for each decision the reason and the rejected alternative.
- **Scope** — when the PR is one of several for a story, or work was deferred. State what is and is not in this PR, and where each deferred item is tracked (task ID or `vmop-NNN`).
- **Compatibility and upgrade** — **required** when the PR changes anything under `api/`, CRDs, conversion, webhooks, defaults, or how existing VMs are reconciled. Answer each line or write `N/A: <reason>`: older API versions and older clients (round trips, older writers); existing objects after upgrade; version skew (operator, vCenter, other Supervisor components) and rollback; feature or capability gate.
- **Reviewer guide** — when the change is large or mixes hand-written and generated code. Say where to start, which files are generated (and by which command), and the risky or subtle parts.
- **Special notes for your reviewer** — anything else a reviewer should know.

## Reviewing

- Submitting a pull request using AI tooling does not obviate a reviewer of the responsibility to validate the generated comments. It is **not** the responsibility of the change's author to spend time determining which feedback is actually valid.
