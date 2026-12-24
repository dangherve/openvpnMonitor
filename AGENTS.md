# Repository instructions

- Work on the `chatgpt` branch only. Create it from the intended base branch if
  necessary; ask the user if branch creation is blocked or the base is unclear.
  Never commit, push, merge, or reset another branch without explicit approval.
- Before substantial work, check the requested scope and recommend an appropriate
  reasoning level and qualitative quota cost. Ask before proceeding with
  unnecessarily expensive work when a smaller scope would suffice.
- Review the current repository and applicable instructions before editing. Flag
  missing, outdated, or conflicting instructions; do not modify this file
  without the user's approval.
- Keep changes focused, readable and simple. Avoid unrelated refactoring,
  unnecessary dependencies, frameworks, minification and legacy compatibility
  complexity unless specifically requested.
- Keep the Go collector independent from the PHP/JavaScript dashboard. Preserve
  the MariaDB schema, row ownership and transaction semantics unless a schema
  change is explicitly requested. Existing deployment configuration should
  remain compatible where practical.
- Keep real credentials and local configuration out of Git. Use placeholders in
  examples and preserve separate collector and read-only web database accounts.
- Update example configuration, README and regression tests when configuration
  or behavior changes. Run relevant tests and lint/build checks before delivery.
  Clearly report any checks that could not be run.
- Use clear, focused commit messages. Verify the published commit and confirm
  `master` was not changed.
