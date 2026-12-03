# Web ⇄ mobile changes still to carry over

A product's web/desktop app and its phone apps are the same product: a page, section, field, action or rule added
or changed on one side must reach the other (see `CLAUDE.md`, "Web and mobile stay in step"). Whoever makes a
change that the other side does not have yet adds an entry here **in the same commit**, newest first. Whoever
builds it on the other side flips `Done on the other side` to `yes` (with their commit).

Entry format:

```
## YYYY-MM-DD — <one line: what changed, as the user sees it>
- By: <name> · Commit: <short hash or branch>
- Made in: <web/desktop admin | web/desktop staff | mobile owner app | mobile staff app | …>
- Needed in: <the matching app(s) on the other side>
- Files: <paths>
- API: <endpoints / fields it uses, or "none">
- Done on the other side: no
```

---

<!-- New entries go below this line, newest first. -->
