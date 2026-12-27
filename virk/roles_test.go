package virk

import (
	"encoding/json"
	"testing"
)

func ownersFrom(t *testing.T, relations string) []Owner {
	t.Helper()
	var rels []deltagerRelation
	if err := json.Unmarshal([]byte(relations), &rels); err != nil {
		t.Fatal(err)
	}
	return buildOwners(rels, "2025-06-01")
}

func checkOwners(t *testing.T, got, want []Owner) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d owners, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("owner %d:\n got %+v\nwant %+v", i, got[i], want[i])
		}
	}
}

func TestBuildOwnersFormerAndCurrentAuditor(t *testing.T) {
	got := ownersFrom(t, `[
		{"deltager": {"navne": [{"navn": "Gammel Revision ApS"}]}, "organisationer": [{"hovedtype": "REVISION", "medlemsData": [{"attributter": [
			{"type": "FUNKTION", "vaerdier": [{"vaerdi": "REVISION", "periode": {"gyldigFra": "2015-01-01", "gyldigTil": "2020-05-31"}}]}]}]}]},
		{"deltager": {"navne": [{"navn": "Ny Revision ApS"}]}, "organisationer": [{"hovedtype": "REVISION", "medlemsData": [{"attributter": [
			{"type": "FUNKTION", "vaerdier": [{"vaerdi": "REVISION", "periode": {"gyldigFra": "2020-06-01", "gyldigTil": null}}]}]}]}]}
	]`)
	checkOwners(t, got, []Owner{
		{Name: "Gammel Revision ApS", Role: "Revisor", RolePeriod: RolePeriod{StartedAt: "2015-01-01", EndedAt: "2020-05-31"}},
		{Name: "Ny Revision ApS", Role: "Revisor", RolePeriod: RolePeriod{StartedAt: "2020-06-01", Active: true}},
	})
}

func TestBuildOwnersChangedShare(t *testing.T) {
	got := ownersFrom(t, `[{"deltager": {"navne": [{"navn": "Test Testesen"}]}, "organisationer": [{"hovedtype": "REGISTER", "organisationsNavn": [{"navn": "EJERREGISTER"}], "medlemsData": [{"attributter": [
		{"type": "EJERANDEL_PROCENT", "vaerdier": [
			{"vaerdi": "0.5", "periode": {"gyldigFra": "2020-01-01", "gyldigTil": null}},
			{"vaerdi": "1", "periode": {"gyldigFra": "2018-01-01", "gyldigTil": "2019-12-31"}}]},
		{"type": "FUNKTION", "vaerdier": [{"vaerdi": "EJERREGISTER", "periode": {"gyldigFra": "2018-01-01", "gyldigTil": null}}]}
	]}]}]}]`)
	checkOwners(t, got, []Owner{
		{Name: "Test Testesen", Role: "Legal ejer", OwnershipPct: "100", RolePeriod: RolePeriod{StartedAt: "2018-01-01", EndedAt: "2019-12-31"}},
		{Name: "Test Testesen", Role: "Legal ejer", OwnershipPct: "50", RolePeriod: RolePeriod{StartedAt: "2020-01-01", Active: true}},
	})
}

func TestBuildOwnersReturningMember(t *testing.T) {
	// A second stint makes the person current again, whatever order the stints come in.
	got := ownersFrom(t, `[{"deltager": {"navne": [{"navn": "Test Testesen"}]}, "organisationer": [{"hovedtype": "LEDELSESORGAN", "medlemsData": [
		{"attributter": [{"type": "FUNKTION", "vaerdier": [{"vaerdi": "FORMAND", "periode": {"gyldigFra": "2022-01-01", "gyldigTil": null}}]}]},
		{"attributter": [{"type": "FUNKTION", "vaerdier": [{"vaerdi": "BESTYRELSESMEDLEM", "periode": {"gyldigFra": "2010-01-01", "gyldigTil": "2012-01-01"}}]}]}
	]}]}]`)
	checkOwners(t, got, []Owner{
		{Name: "Test Testesen", Role: "Bestyrelsesmedlem", RolePeriod: RolePeriod{StartedAt: "2010-01-01", EndedAt: "2012-01-01"}},
		{Name: "Test Testesen", Role: "Formand", RolePeriod: RolePeriod{StartedAt: "2022-01-01", Active: true}},
	})
}

func TestBuildOwnersUndatedAndFutureEnd(t *testing.T) {
	got := ownersFrom(t, `[
		{"deltager": {"navne": [{"navn": "A"}]}, "organisationer": [{"hovedtype": "STIFTERE", "medlemsData": []}]},
		{"deltager": {"navne": [{"navn": "B"}]}, "organisationer": [{"hovedtype": "LEDELSESORGAN", "medlemsData": [{"attributter": [
			{"type": "FUNKTION", "vaerdier": [{"vaerdi": "DIREKTØR", "periode": {"gyldigFra": "2020-01-01", "gyldigTil": "2025-06-30"}}]}]}]}]}
	]`)
	checkOwners(t, got, []Owner{
		{Name: "A", Role: "Stifter", RolePeriod: RolePeriod{Active: true, Undated: true}},
		{Name: "B", Role: "Direktør", RolePeriod: RolePeriod{StartedAt: "2020-01-01", EndedAt: "2025-06-30", Active: true}},
	})
}

func TestMergeValues(t *testing.T) {
	val := func(v, from, to string) attributVaerdi {
		a := attributVaerdi{Vaerdi: v}
		a.Periode.GyldigFra = from
		if to != "" {
			a.Periode.GyldigTil = &to
		}
		return a
	}
	got := mergeValues([]attributVaerdi{
		val("X", "2015-01-01", "2015-12-31"),
		val("X", "2016-01-01", "2017-12-31"), // next day: same period
		val("X", "2019-01-01", ""),           // gap: new period
	})
	if len(got) != 2 {
		t.Fatalf("got %d periods, want 2: %+v", len(got), got)
	}
	if got[0].from() != "2015-01-01" || got[0].to() != "2017-12-31" {
		t.Errorf("first period = %s to %s", got[0].from(), got[0].to())
	}
	if got[1].from() != "2019-01-01" || got[1].to() != "" {
		t.Errorf("second period = %s to %s", got[1].from(), got[1].to())
	}
}

func TestOwnerRegisterRole(t *testing.T) {
	tests := []struct{ register, want string }{
		{"EJERREGISTER", "Legal ejer"},
		{"Reelle ejere", "Reel ejer"},
		{"", "Ejer"},
	}
	for _, tt := range tests {
		org := deltagerOrganisation{Hovedtype: "REGISTER", OrganisationsNavn: []periodedString{{Navn: tt.register}}}
		if got := org.role(""); got != tt.want {
			t.Errorf("role for %q = %q, want %q", tt.register, got, tt.want)
		}
	}
}
