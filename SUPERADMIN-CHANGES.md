# Super admin changes to port into the ERP

The ERP's Gold Finance product page is the main copy of this super admin (see `CLAUDE.md`). Every change to the
super admin — `frontend/modules/superadmin/` (including `kit/`) or `backend/modules/SuperAdmin/` and the
migrations it needs — gets an entry here **in the same commit**, newest first. The lead ports entries marked
`Ported to ERP: no` and flips them to `yes`.

Entry format:

```
## YYYY-MM-DD — <one line: what changed, as the admin sees it>
- By: <name> · Commit: <short hash or branch>
- Files: <paths>            (write **kit** if anything under modules/superadmin/kit changed)
- API: <new/changed endpoint or request/response fields, or "none">
- Migration: <file, or "none">
- Notes: <defaults, anything the ERP copy must match>
- Ported to ERP: no
```

---

<!-- New entries go below this line, newest first. -->
