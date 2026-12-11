package run

// legacyFamilies maps the name each task family had while its runs came
// from Vikunja only to its source-neutral one. Runs, decisions and
// identities stored before carry the old names, and the deployed
// dispatch configuration may still key its templates by them, so
// ParseFamily, and with it every JSON decode of a Family, reads an old
// name as the new one. The last three are dispatch's label-mode template
// keys (dispatch.OpsFamily and its siblings), which name no run family.
var legacyFamilies = []struct{ old, current Family }{
	{"vikunja-implement", TaskImplement},
	{"vikunja-discuss", TaskDiscuss},
	{"vikunja-followup", TaskFollowUp},
	{"vikunja-followup-answer", TaskFollowUpAnswer},
	{"vikunja-followup-discuss", TaskFollowUpDiscuss},
	{"vikunja-wake", TaskWake},
	{"vikunja-wake-discuss", TaskWakeDiscuss},
	{"vikunja-ops", "task-ops"},
	{"vikunja-aws-apply", "task-aws-apply"},
	{"vikunja-ansible-apply", "task-ansible-apply"},
}

// ParseFamily is the family a stored or configured name means: its
// source-neutral name for a legacy one, any other name as it is.
func ParseFamily(name string) Family {
	for _, l := range legacyFamilies {
		if l.old == Family(name) {
			return l.current
		}
	}
	return Family(name)
}

// IsLegacyFamily reports whether name is a family's legacy name.
func IsLegacyFamily(name string) bool {
	return ParseFamily(name) != Family(name)
}

// UnmarshalText reads a family by ParseFamily, so a JSON identity,
// decision or configuration key naming a legacy family decodes as its
// current one.
func (f *Family) UnmarshalText(text []byte) error {
	*f = ParseFamily(string(text))
	return nil
}

// FamilyNames are the names a stored run of one of families may carry,
// for a query on the runs' family column: each family's, then the
// legacy names of those that had one.
func FamilyNames(families []Family) []string {
	out := make([]string, 0, len(families))
	for _, f := range families {
		out = append(out, string(f))
	}
	for _, f := range families {
		for _, l := range legacyFamilies {
			if l.current == f {
				out = append(out, string(l.old))
			}
		}
	}
	return out
}
