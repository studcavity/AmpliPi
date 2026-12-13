# Old config fixtures

`example_house_<tag>.json` is `docs/example_house.json` as it was at that release tag. Each
distinct version of that file is kept (releases between two tags that share a file are
covered by the older one). `tests/test_config_migration.py` loads every file here with the
current software. When a release changes the config format, add the previous release's file.

Regenerate one with `git show <tag>:docs/example_house.json > tests/configs/example_house_<tag>.json`.

Old configs are upgraded by `amplipi/migrations.py` (see `okf/architecture/state-and-api.md`).
