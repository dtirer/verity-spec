# demo-app

Product behavior is defined in `spec/`; every acceptance criterion has an ID, and every platform folder has tests named with the IDs it owns. Start with CLAUDE.md.

```bash
go tool verity conventions            # the spec format
go tool verity init-platform web      # add a platform folder (and its CI job)
go tool verity check                  # lint the spec
go tool verity check web              # web's tests cover what web owns
go tool verity parity                 # criterion × platform matrix
go tool verity sync                   # regenerate CI and CLAUDE.md blocks after upgrading verity
```
