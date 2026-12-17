package dbplan

import (
	"fmt"
	"testing"
)

// Published revisions are the reference for existing installations, including
// the SQL supplied by a pinned Protoflow module. Append new migrations. Never
// change the digest of a step that older services have already recorded.
func TestPublishedMigrationIdentity(t *testing.T) {
	expected := map[string]string{
		"storage/1": "e0631d9a6373ab2029576e54076c4633af15ebce84a88b66ca4aeb34640d27f3",
		"storage/2": "b5c8a41cb7d0b20351a74160102e8a23647d6abc51fd3ffb1e361110d54889c3",
		"sales/1":   "4fd16d57f2fff941f2e18bc0336a1bc1e23bf77df06c7301866b7e848d5398bd",
		"journal/1": "4f725c04e30bd8b7ec2f874a29816c8c960ebf2156d2bb5569453e0cd1bcfa58",
	}
	migrations := steps(Profile{Service: "payments", Sales: true, Journal: true})
	for _, s := range migrations {
		id := fmt.Sprintf("%s/%d", s.Component, s.Version)
		if expected[id] != s.SHA256 {
			t.Errorf("unexpected revision %s with digest %s. Add new revisions separately", id, s.SHA256)
		}
		delete(expected, id)
	}
	if len(expected) != 0 {
		t.Fatalf("missing published revisions %v", expected)
	}
}
