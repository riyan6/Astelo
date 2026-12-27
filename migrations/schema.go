package migrations

import _ "embed"

//go:embed 001_init.sql
var SQL string

//go:embed 002_fixed_entry.sql
var FixedEntry string

//go:embed 003_enrollment.sql
var Enrollment string

//go:embed 004_local_services.sql
var LocalServices string

//go:embed 005_multi_entry.sql
var MultiEntry string

//go:embed 006_profiles.sql
var Profiles string

//go:embed 007_clash.sql
var Clash string

//go:embed 008_forward_names_latency.sql
var ForwardNamesLatency string

//go:embed 009_direct_nodes.sql
var DirectNodes string

//go:embed 010_udp_forward.sql
var UDPForward string

//go:embed 011_grid_order.sql
var GridOrder string

//go:embed 012_subscription_domain.sql
var SubscriptionDomain string

const Version = 12
