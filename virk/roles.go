package virk

import (
	"sort"
	"time"
)

// RolePeriod says when a registered role was held. Every role a deltager has or has had is
// kept in the register, so the dates decide whether it is current.
type RolePeriod struct {
	StartedAt string `json:"startedAt,omitempty"`
	EndedAt   string `json:"endedAt,omitempty"`
	// Active is true unless the register gives an end date that has passed.
	Active bool `json:"active"`
	// Undated is true when the register gives no dates at all. Active is then only an
	// assumption.
	Undated bool `json:"undated,omitempty"`
}

func newRolePeriod(from, to, today string) RolePeriod {
	return RolePeriod{
		StartedAt: from,
		EndedAt:   to,
		Active:    to == "" || to >= today,
		Undated:   from == "" && to == "",
	}
}

type rolePeriod struct {
	RolePeriod
	funktion  string
	ejerandel string
}

// rolePeriods splits one organisation entry (a deltager's board seat, ownership, audit
// engagement, ...) into the periods it consists of, oldest first.
//
// Each medlemsData element is a separate stint, and each attribute value has its own period.
// An ownership share decides the periods if there is one, so a changed share gives a new
// period; otherwise FUNKTION does, so moving from board member to chair gives a new period.
func rolePeriods(md []medlemsData, today string) []rolePeriod {
	var out []rolePeriod
	for _, m := range md {
		var funktioner, andele, others []attributVaerdi
		for _, a := range m.Attributter {
			switch a.Type {
			case "FUNKTION":
				funktioner = append(funktioner, a.Vaerdier...)
			case "EJERANDEL_PROCENT":
				andele = append(andele, a.Vaerdier...)
			default:
				others = append(others, a.Vaerdier...)
			}
		}
		funktioner, andele = mergeValues(funktioner), mergeValues(andele)

		switch {
		case len(andele) > 0:
			for _, v := range andele {
				out = append(out, rolePeriod{
					RolePeriod: newRolePeriod(v.from(), v.to(), today),
					funktion:   valueDuring(funktioner, v),
					ejerandel:  v.Vaerdi,
				})
			}
		case len(funktioner) > 0:
			for _, v := range funktioner {
				out = append(out, rolePeriod{
					RolePeriod: newRolePeriod(v.from(), v.to(), today),
					funktion:   v.Vaerdi,
				})
			}
		default:
			from, to := span(others)
			out = append(out, rolePeriod{RolePeriod: newRolePeriod(from, to, today)})
		}
	}
	if len(out) == 0 {
		out = append(out, rolePeriod{RolePeriod: newRolePeriod("", "", today)})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartedAt < out[j].StartedAt })
	return out
}

func (v attributVaerdi) from() string { return v.Periode.GyldigFra }

func (v attributVaerdi) to() string {
	if v.Periode.GyldigTil == nil {
		return ""
	}
	return *v.Periode.GyldigTil
}

// mergeValues sorts values by start date and joins neighbours that hold the same value
// without a gap, which the register splits when it re-registers an unchanged role.
func mergeValues(values []attributVaerdi) []attributVaerdi {
	sorted := append([]attributVaerdi(nil), values...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].from() < sorted[j].from() })
	var out []attributVaerdi
	for _, v := range sorted {
		if n := len(out); n > 0 && out[n-1].Vaerdi == v.Vaerdi && adjoins(out[n-1].to(), v.from()) {
			if out[n-1].to() != "" && (v.to() == "" || v.to() > out[n-1].to()) {
				out[n-1].Periode.GyldigTil = v.Periode.GyldigTil
			}
			continue
		}
		out = append(out, v)
	}
	return out
}

// adjoins reports whether a period starting at `from` overlaps or directly follows one
// ending at `to` ("" means it has not ended).
func adjoins(to, from string) bool {
	if to == "" || from <= to {
		return true
	}
	end, err := time.Parse(time.DateOnly, to)
	return err == nil && from == end.AddDate(0, 0, 1).Format(time.DateOnly)
}

// valueDuring returns the last of the (sorted) values whose period overlaps p.
func valueDuring(values []attributVaerdi, p attributVaerdi) string {
	for i := len(values) - 1; i >= 0; i-- {
		v := values[i]
		if (p.to() == "" || v.from() <= p.to()) && (v.to() == "" || v.to() >= p.from()) {
			return v.Vaerdi
		}
	}
	return ""
}

// span returns the first start and the last end of the values; the end is "" if any is open.
func span(values []attributVaerdi) (from, to string) {
	for i, v := range values {
		if i == 0 || v.from() < from {
			from = v.from()
		}
		if i == 0 || (to != "" && (v.to() == "" || v.to() > to)) {
			to = v.to()
		}
	}
	return from, to
}

func today() string { return time.Now().Format(time.DateOnly) }
