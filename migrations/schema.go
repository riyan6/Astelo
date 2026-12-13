package migrations

import _ "embed"

//go:embed 001_init.sql
var SQL string

//go:embed 002_fixed_entry.sql
var FixedEntry string

const Version = 2
