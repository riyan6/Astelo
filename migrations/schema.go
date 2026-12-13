package migrations

import _ "embed"

//go:embed 001_init.sql
var SQL string

//go:embed 002_fixed_entry.sql
var FixedEntry string

//go:embed 003_enrollment.sql
var Enrollment string

const Version = 3
