package posta

import (
	"slices"
	"testing"
)

// Plan Sandučića, novo ponašanje 2: neispravna adresa se javlja, a ime uz
// adresu i ispravne adrese ne.
func TestNeispravneAdrese(t *testing.T) {
	g := NeispravneAdrese("Ana Anić <ana@voda.hr>, ivo@@voda.hr; kolega@voda.hr, marko@ , Vodogradnja d.o.o.")
	if !slices.Equal(g, []string{"ivo@@voda.hr", "marko@"}) {
		t.Errorf("neispravne adrese: %q", g)
	}
	if g := NeispravneAdrese("ana@voda.hr, <ivo@voda.hr>"); len(g) != 0 {
		t.Errorf("ispravne adrese javljene kao krive: %q", g)
	}
}

func TestDodatneAdrese(t *testing.T) {
	for _, x := range []struct {
		upisano         string
		ispravne, krive []string
	}{
		{"", nil, nil},
		{" , ;", nil, nil},
		{"ana@primjer.hr, Ivo@Primjer.hr; ana@primjer.hr", []string{"ana@primjer.hr", "ivo@primjer.hr"}, nil},
		{"Ana Anić <ana@primjer.hr>; Tvrtka d.o.o. <ured@primjer.hr>, <ivo@primjer.hr>", []string{"ana@primjer.hr", "ured@primjer.hr", "ivo@primjer.hr"}, nil},
		{"ana@primjer.hr ivo@primjer.hr\nmara@primjer.hr", []string{"ana@primjer.hr", "ivo@primjer.hr", "mara@primjer.hr"}, nil},
		{"ana@primjer.hr, ivo.primjer.hr, ivo@@primjer.hr", []string{"ana@primjer.hr"}, []string{"ivo.primjer.hr", "ivo@@primjer.hr"}},
		{"ana@primjer.hr ivo", nil, []string{"ana@primjer.hr ivo"}},
		{"ana.primjer.hr <ivo@primjer.hr>", []string{"ivo@primjer.hr"}, []string{"ana.primjer.hr"}},
		{`mara@primjer.hr, "ana.anic.primjer.hr" Ivo Ivić <ivo@primjer.hr>`, []string{"mara@primjer.hr", "ivo@primjer.hr"}, []string{"ana.anic.primjer.hr"}},
		{"Ana Anić <ana.primjer.hr> Ivo Ivić <ivo@primjer.hr>", []string{"ivo@primjer.hr"}, []string{"ana.primjer.hr"}},
		{"Portal Primjer.hr <info@drugi.hr>, ured.primjer.hr <ana@ured.primjer.hr>", []string{"info@drugi.hr", "ana@ured.primjer.hr"}, nil},
		{"Uredništvo Primjer.hr <ured@primjer.hr>", []string{"ured@primjer.hr"}, nil},
		{"dr.sc. Ana Anić <ana@primjer.hr>, I.Rak dipl.ing <a@primjer.hr>, ivo.ivic <Ivo.Ivic@primjer.hr>, Tvrtka d.o.o. <t@primjer.hr>", []string{"ana@primjer.hr", "a@primjer.hr", "ivo.ivic@primjer.hr", "t@primjer.hr"}, nil},
		{"kriva adresa, Ana <ana>", nil, []string{"kriva adresa", "<ana>"}},
	} {
		ispravne, krive := DodatneAdrese(x.upisano)
		if !slices.Equal(ispravne, x.ispravne) || !slices.Equal(krive, x.krive) {
			t.Errorf("%q: ispravne %q, krive %q", x.upisano, ispravne, krive)
		}
	}
}

// Adrese zalijepljene iz programa za poštu ili Worda: navodnici oko adrese
// ili imena sa zarezom ne smiju proizvesti krivu adresu ni rastaviti ime, a
// nevidljivi znakovi uz adresu se ne uzimaju u obzir.
func TestDodatneAdreseNavodniciINevidljiviZnakovi(t *testing.T) {
	for _, x := range []struct {
		upisano         string
		ispravne, krive []string
	}{
		{`'ana@primjer.hr' <ana@primjer.hr>`, []string{"ana@primjer.hr"}, nil},
		{`"Anić, Ana" <ana@primjer.hr>`, []string{"ana@primjer.hr"}, nil},
		{`"Anić, Ana" <ana@primjer.hr>; "Ivić, Ivo" <ivo@primjer.hr>`, []string{"ana@primjer.hr", "ivo@primjer.hr"}, nil},
		{"\"Anić, Ana\" <ana@primjer.hr>\n\"Ivić, Ivo\" <ivo@primjer.hr>", []string{"ana@primjer.hr", "ivo@primjer.hr"}, nil},
		{"\ufeffana@primjer.hr, ivo@primjer.hr\u200b, \u00a0mara@primjer.hr", []string{"ana@primjer.hr", "ivo@primjer.hr", "mara@primjer.hr"}, nil},
		{"\u201eAnić, Ana\u201d <ana@primjer.hr>", []string{"ana@primjer.hr"}, nil},
		{"ana@@primjer.hr\u200b", nil, []string{"ana@@primjer.hr"}},
		{`Ana 5" <ana@primjer.hr>, ivo@primjer.hr; mara@primjer.hr`, []string{"ana@primjer.hr", "ivo@primjer.hr", "mara@primjer.hr"}, nil},
		{`"Anić, Ana <ana@primjer.hr>; "Ivić, Ivo" <ivo@primjer.hr>`, []string{"ana@primjer.hr", "ivo@primjer.hr"}, []string{`"Anić`}},
		{`"ana.anic"@primjer.hr`, []string{"ana.anic@primjer.hr"}, nil},
		{`'Anić, Ana' <ana@primjer.hr>`, []string{"ana@primjer.hr"}, nil},
		{`Ana D'Anić <ana@primjer.hr>, ivo@primjer.hr`, []string{"ana@primjer.hr", "ivo@primjer.hr"}, nil},
		{"‘Anić, Ana’ <ana@primjer.hr>", []string{"ana@primjer.hr"}, nil},
		{"„Anić, Ana“ <ana@primjer.hr>", []string{"ana@primjer.hr"}, nil},
		{`"Anić <ana@primjer.hr>, ivo@primjer.hr`, []string{"ana@primjer.hr", "ivo@primjer.hr"}, nil},
		{"\"Anić\nivo@primjer.hr", []string{"ivo@primjer.hr"}, []string{`"Anić`}},
	} {
		ispravne, krive := DodatneAdrese(x.upisano)
		if !slices.Equal(ispravne, x.ispravne) || !slices.Equal(krive, x.krive) {
			t.Errorf("%q: ispravne %q, krive %q", x.upisano, ispravne, krive)
		}
	}
}

// Svi oblici koji su na osnovici f1df18901 prolazili bez krivih adresa moraju
// i dalje prolaziti bez njih. Ostale riječi u polju i dalje se javljaju kao
// krive adrese.
func TestDodatneAdreseKaoNaOsnovici(t *testing.T) {
	for _, x := range []struct {
		upisano  string
		ispravne []string
	}{
		{"", nil},
		{" , ;", nil},
		{"ana@primjer.hr, Ivo@Primjer.hr; ana@primjer.hr", []string{"ana@primjer.hr", "ivo@primjer.hr"}},
		{"Ana Anić <ana@primjer.hr>; Tvrtka d.o.o. <ured@primjer.hr>, <ivo@primjer.hr>", []string{"ana@primjer.hr", "ured@primjer.hr", "ivo@primjer.hr"}},
		{"ana@primjer.hr ivo@primjer.hr\nmara@primjer.hr", []string{"ana@primjer.hr", "ivo@primjer.hr", "mara@primjer.hr"}},
		{"Portal Primjer.hr <info@drugi.hr>, ured.primjer.hr <ana@ured.primjer.hr>", []string{"info@drugi.hr", "ana@ured.primjer.hr"}},
		{"Uredništvo Primjer.hr <ured@primjer.hr>", []string{"ured@primjer.hr"}},
		{"dr.sc. Ana Anić <ana@primjer.hr>, I.Rak dipl.ing <a@primjer.hr>, ivo.ivic <Ivo.Ivic@primjer.hr>, Tvrtka d.o.o. <t@primjer.hr>", []string{"ana@primjer.hr", "a@primjer.hr", "ivo.ivic@primjer.hr", "t@primjer.hr"}},
		{`Ana 5" <ana@primjer.hr>, ivo@primjer.hr; mara@primjer.hr`, []string{"ana@primjer.hr", "ivo@primjer.hr", "mara@primjer.hr"}},
		{"\ufeffana@primjer.hr, ivo@primjer.hr\u200b, \u00a0mara@primjer.hr", []string{"ana@primjer.hr", "ivo@primjer.hr", "mara@primjer.hr"}},
		{`'ana@primjer.hr' <ana@primjer.hr>`, []string{"ana@primjer.hr"}},
		{`"ana.anic"@primjer.hr`, []string{"ana.anic@primjer.hr"}},
		{`Ana D'Anić <ana@primjer.hr>, ivo@primjer.hr`, []string{"ana@primjer.hr", "ivo@primjer.hr"}},
	} {
		ispravne, krive := DodatneAdrese(x.upisano)
		if len(krive) != 0 || !slices.Equal(ispravne, x.ispravne) {
			t.Errorf("%q: ispravne %q, krive %q", x.upisano, ispravne, krive)
		}
	}
}

// Ime u navodnicima nije primatelj ni kad u njemu piše adresa: pismo ide samo
// na adresu u šiljastim zagradama. Kad je ime druga adresa, ne zna se tko je
// trebao dobiti pismo, pa se ime javlja kao kriva adresa.
func TestDodatneAdreseImeKaoAdresa(t *testing.T) {
	for _, x := range []struct {
		upisano         string
		ispravne, krive []string
	}{
		{`"ivo@primjer.hr" <ana@primjer.hr>`, []string{"ana@primjer.hr"}, []string{`"ivo@primjer.hr"`}},
		{`mara@primjer.hr, 'ivo@primjer.hr'<ana@primjer.hr>`, []string{"mara@primjer.hr", "ana@primjer.hr"}, []string{"'ivo@primjer.hr'"}},
		{"„ivo@primjer.hr” <ana@primjer.hr>", []string{"ana@primjer.hr"}, []string{"„ivo@primjer.hr”"}},
		{`"ivo@@primjer.hr" <ana@primjer.hr>`, []string{"ana@primjer.hr"}, []string{`"ivo@@primjer.hr"`}},
		{`"Ana@Primjer.hr" <ana@primjer.hr>`, []string{"ana@primjer.hr"}, nil},
		{`"'ana@primjer.hr'" <ana@primjer.hr>`, []string{"ana@primjer.hr"}, nil},
		{`"Anić, Ana (ivo@primjer.hr)" <ana@primjer.hr>`, []string{"ana@primjer.hr"}, nil},
		{`"Ana @ ured" <ana@primjer.hr>`, []string{"ana@primjer.hr"}, nil},
		{`"ivo@primjer.hr" <ana.primjer.hr>`, nil, []string{`"ivo@primjer.hr"`, "<ana.primjer.hr>"}},
		{`"ivo@primjer.hr" ana@primjer.hr`, []string{"ivo@primjer.hr", "ana@primjer.hr"}, nil},
		{`"ivo@primjer.hr" <ana@primjer.hr> <mara@primjer.hr>`, []string{"ivo@primjer.hr", "ana@primjer.hr", "mara@primjer.hr"}, nil},
		{`ivo@primjer.hr <ana@primjer.hr>`, []string{"ivo@primjer.hr", "ana@primjer.hr"}, nil},
	} {
		ispravne, krive := DodatneAdrese(x.upisano)
		if !slices.Equal(ispravne, x.ispravne) || !slices.Equal(krive, x.krive) {
			t.Errorf("%q: ispravne %q, krive %q", x.upisano, ispravne, krive)
		}
	}
}
