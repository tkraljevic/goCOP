package web

import (
	"fmt"
	"strings"
	"time"

	"gocop/internal/models"
)

// agoVrh je starost zadnjeg očitanja na vrhu stranice letve: humanAgo, a za
// očitanje starije od 14 dana, kojem on piše samo datum, datum i sat.
func agoVrh(t time.Time) string {
	if !t.IsZero() && time.Since(t) >= 14*24*time.Hour {
		return t.In(models.Zagreb).Format("02.01.2006 15:04")
	}
	return humanAgo(t)
}

// agoSaSatom javlja da agoVrh već piše sat očitanja („danas 17:00”, „jučer
// 17:00”, „02.01.2026 17:00”), pa ga pokraj ne treba ponavljati s datumom.
func agoSaSatom(t time.Time) bool { return strings.Contains(agoVrh(t), ":") }

// humanAgo kaže koliko je trenutak star, kako bi to rekao dežurni:
// „prije 20 min“, „danas 07:25“, „jučer 07:10“, „prije 3 d“, inače datum
func humanAgo(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	now := time.Now().In(models.Zagreb)
	lt := t.In(models.Zagreb)
	d := now.Sub(lt)
	switch {
	case d < 0:
		return lt.Format("02.01. 15:04")
	case d < time.Minute:
		return "upravo sad"
	case d < time.Hour:
		return fmt.Sprintf("prije %d min", int(d.Minutes()))
	case lt.YearDay() == now.YearDay() && lt.Year() == now.Year():
		return "danas " + lt.Format("15:04")
	case now.AddDate(0, 0, -1).YearDay() == lt.YearDay() && now.AddDate(0, 0, -1).Year() == lt.Year():
		return "jučer " + lt.Format("15:04")
	case d < 14*24*time.Hour:
		return fmt.Sprintf("prije %d d", int(d.Hours()/24))
	}
	return lt.Format("02.01.2006.")
}

// datumSatHR piše datum i sat s točkom iza godine, razmacima i riječju „u”
// („26. 12. 2026. u 12:44”), a za nulto vrijeme vraća crticu.
func datumSatHR(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return t.In(models.Zagreb).Format("2. 1. 2006. u 15:04")
}
