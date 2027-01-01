package store

// What the store has of two things 1.0 promises (ADR-0150), for the
// list that is written from the engine's own tables.

// EventKinds are the kinds of event the log holds.
func EventKinds() []string { return append([]string(nil), eventKinds...) }

// OldestUpgraded is the earliest layout of a database that Open brings
// to the current one: the layout of v0.7.0. A release of 1.x never
// raises it (ADR-0150, item 5).
const OldestUpgraded = oldestUpgraded
