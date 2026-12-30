// India Post departmental promotion eligibility checker.
// Verify the rules against the current circle notification before real use.
package main

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

type Post string
type Education int
type Community string

const (
	GDS     Post = "GDS"
	MTS     Post = "MTS"
	Postman Post = "POSTMAN" // includes Mail Guard
	PASA    Post = "PA/SA"
	LSG     Post = "LSG+" // LSG and higher clerical grades
	IP      Post = "IP/ASP"

	Below10th Education = 0
	Pass10th  Education = 10
	Pass12th  Education = 12
	Graduate  Education = 15

	UR  Community = "UR"
	OBC Community = "OBC"
	SC  Community = "SC"
	ST  Community = "ST"
)

// Applicant holds the input data. A zero time.Time means "not applicable".
type Applicant struct {
	ID          string
	CurrentPost Post      // mandatory
	Education   Education // mandatory
	GDSJoin     time.Time // mandatory for GDS, and if ever served as GDS
	MTSJoin     time.Time // mandatory for MTS, and if ever served as MTS
	PostmanJoin time.Time // mandatory for Postman
	DOB         time.Time // mandatory for GDS, PA/SA and LSG+ (age limits)
	PAJoin      time.Time // mandatory for PA/SA and LSG+
	LSGJoin     time.Time // mandatory for LSG+
	IPJoin      time.Time // mandatory for IP/ASP

	PAType           string    // mandatory for PA/SA: "PO", "SA", "CORO" or "SBCO"
	Confirmed        bool      // permanent or quasi-permanent
	GoodRecord       bool      // good service record, last 3 years
	RMSWing          bool      // LSG+ working in RMS
	AccountantCutOff time.Time // from the Circle notification
	Community        Community // optional, empty means UR
}

type Result struct {
	Exam     string
	Category string
}

func date(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

var cutOff = date(2022, time.June, 17)

// years counts completed years as on 1 January of the vacancy year.
// Joining after 1 January starts the count from the next 1 January.
func years(join time.Time, vacancyYear int) int {
	if join.IsZero() {
		return 0
	}
	start := join.Year()
	if join.YearDay() != 1 {
		start++
	}
	return max(vacancyYear-start, 0)
}

// age is the completed age as on 1 January of the vacancy year.
func age(dob time.Time, vacancyYear int) int {
	a := vacancyYear - dob.Year()
	if dob.YearDay() != 1 {
		a--
	}
	return a
}

// within reports whether age does not exceed limit on 1 January.
func within(dob time.Time, limit, vacancyYear int) bool {
	return !dob.Before(date(vacancyYear-limit, time.January, 1))
}

// ageOK applies the limit plus community relaxation.
func ageOK(e Applicant, limit, vacancyYear int) bool {
	switch e.Community {
	case SC, ST:
		limit += 5
	case OBC:
		limit += 3
	}
	return within(e.DOB, limit, vacancyYear)
}

func validate(e Applicant) error {
	if strings.TrimSpace(e.ID) == "" {
		return errors.New("Employee ID is mandatory")
	}
	switch e.CurrentPost {
	case GDS:
		if e.GDSJoin.IsZero() || e.DOB.IsZero() {
			return errors.New("GDS needs GDSJoin and DOB")
		}
	case MTS:
		if e.MTSJoin.IsZero() {
			return errors.New("MTS needs MTSJoin")
		}
	case Postman:
		if e.PostmanJoin.IsZero() {
			return errors.New("Postman needs PostmanJoin")
		}
	case PASA:
		if e.PAJoin.IsZero() || e.DOB.IsZero() {
			return errors.New("PA/SA needs PAJoin and DOB")
		}
		if e.PAType != "PO" && e.PAType != "SA" && e.PAType != "CORO" && e.PAType != "SBCO" {
			return errors.New("PAType must be PO, SA, CORO or SBCO")
		}
	case LSG:
		if e.PAJoin.IsZero() || e.LSGJoin.IsZero() || e.DOB.IsZero() {
			return errors.New("LSG+ needs PAJoin, LSGJoin and DOB")
		}
	case IP:
		if e.IPJoin.IsZero() {
			return errors.New("IP/ASP needs IPJoin")
		}
	default:
		return fmt.Errorf("unknown post %q", e.CurrentPost)
	}
	if e.Education != Below10th && e.Education != Pass10th && e.Education != Pass12th && e.Education != Graduate {
		return errors.New("education must be 0, 10, 12 or 15")
	}
	return nil
}

// Check returns the exams the employee can apply for in a vacancy year.
func Check(e Applicant, vy int) ([]Result, error) {
	if err := validate(e); err != nil {
		return nil, err
	}
	var out []Result
	add := func(ok bool, exam, cat string) {
		if ok {
			out = append(out, Result{exam, cat})
		}
	}

	// Exams for PA/SA and above.
	switch e.CurrentPost {
	case PASA, LSG:
		ipLimit := 45
		if e.Community == SC || e.Community == ST {
			ipLimit = 50
		}
		add(years(e.PAJoin, vy) >= 8 && within(e.DOB, ipLimit, vy), "IP", "-")
		if e.CurrentPost == LSG {
			add(!e.RMSWing && years(e.LSGJoin, vy) >= 5, "PSB", "-")
			return out, nil
		}
		// Actual continuous service on the notified date, not the 1 January rule.
		c := e.AccountantCutOff
		add(!c.IsZero() && !e.PAJoin.AddDate(3, 0, 0).After(c) && e.Confirmed && e.GoodRecord &&
			(e.PAType == "PO" || e.PAType == "SA"), "ACC", "-")
		return out, nil
	case IP:
		add(years(e.IPJoin, vy) >= 5, "PSB", "-")
		return out, nil
	}

	gds := years(e.GDSJoin, vy)
	mts := years(e.MTSJoin, vy)
	pm := years(e.PostmanJoin, vy)

	// Earliest regular (Level 1-3) joining date, and earliest joining overall.
	regular := e.MTSJoin
	if regular.IsZero() || (!e.PostmanJoin.IsZero() && e.PostmanJoin.Before(regular)) {
		regular = e.PostmanJoin
	}
	first := regular
	if !e.GDSJoin.IsZero() {
		first = e.GDSJoin
	}
	combined := years(regular, vy)
	total := years(first, vy) // assumes no break in service

	if e.CurrentPost == GDS {
		add(gds >= 3 && e.Education >= Pass10th, "MTS", "-")
		add(gds >= 5 && e.Education >= Pass10th && ageOK(e, 50, vy), "Postman", "-")
		need := 8
		if !e.GDSJoin.After(cutOff) {
			need = 5
		}
		add(gds >= need && e.Education >= Pass12th && ageOK(e, 40, vy), "PA/SA", "C")
		return out, nil
	}

	var catA bool
	if e.CurrentPost == MTS {
		add(e.Education >= Pass12th && (mts >= 3 || (!e.GDSJoin.IsZero() && total >= 5)), "Postman", "-")
		catA = mts >= 5 && e.Education >= Pass12th
	} else {
		catA = pm >= 3 || combined >= 5
	}

	// Category B: regular staff who were once GDS.
	need := 8
	if !e.GDSJoin.After(cutOff) {
		need = 5
	}
	catB := !e.GDSJoin.IsZero() && total >= need &&
		(e.CurrentPost == Postman || e.Education >= Pass12th)

	if catA {
		add(true, "PA/SA", "A")
	} else {
		add(catB, "PA/SA", "B")
	}
	return out, nil
}

var examNames = map[string]string{
	"MTS":     "Multi Tasking Staff (MTS)",
	"Postman": "Postman / Mail Guard",
	"PA/SA":   "Postal Assistant / Sorting Assistant (PA/SA)",
	"ACC":     "PO & RMS Accountant",
	"IP":      "Inspector Posts",
	"PSB":     "Postal Service Group B",
}

// Sentences turns the results into readable eligibility statements.
func Sentences(e Applicant, vy int, res []Result) []string {
	if len(res) == 0 {
		return []string{fmt.Sprintf("Employee %s (%s) is not eligible for any promotion exam in vacancy year %d.",
			e.ID, e.CurrentPost, vy)}
	}
	var out []string
	for _, r := range res {
		cat := ""
		if r.Category != "-" {
			cat = " under Category " + r.Category
		}
		out = append(out, fmt.Sprintf("Employee %s (%s) is eligible for the %s examination%s for vacancy year %d.",
			e.ID, e.CurrentPost, examNames[r.Exam], cat, vy))
		if e.CurrentPost == GDS || r.Exam == "PSB" {
			out[len(out)-1] += " (Provisional: confirm with the official notification.)"
		}
	}
	return out
}