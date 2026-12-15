package models

import "strings"

// CrticaDijela je početak retka dijela dionice u opisu dionice akta
const CrticaDijela = "– "

// RetciSCrticom su dijelovi dionice kako ih akt nabraja, svaki u svom retku,
// bez crtice na početku. Opis bez retka s crticom vraća nil i piše se kao
// jedan odlomak, kako su pisani i akti prije dijelova.
func (d AktDionica) RetciSCrticom() []string {
	if !strings.HasPrefix(d.Opis, CrticaDijela) && !strings.Contains(d.Opis, "\n"+CrticaDijela) {
		return nil
	}
	var out []string
	for _, r := range strings.Split(d.Opis, "\n") {
		if r = strings.TrimSpace(strings.TrimPrefix(r, CrticaDijela)); r != "" {
			out = append(out, r)
		}
	}
	return out
}
