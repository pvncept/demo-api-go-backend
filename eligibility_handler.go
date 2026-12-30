package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// toDate converts a stored date; a missing value becomes the zero time.
func toDate(value *string) (time.Time, error) {
	if value == nil || *value == "" {
		return time.Time{}, nil
	}
	return time.Parse("2006-01-02", *value)
}

// toApplicant converts a database record into the input of the rules.
func toApplicant(e Employee) (Applicant, error) {
	if e.Education == nil {
		return Applicant{}, errors.New("education is missing")
	}

	a := Applicant{
		ID:          e.EmployeeID,
		CurrentPost: Post(e.CurrentPost),
		Education:   Education(*e.Education),
		Community:   Community(e.Community),
		Confirmed:   e.IsConfirmed,
		GoodRecord:  e.HasGoodRecord,
		RMSWing:     e.InRMSWing,
	}
	if e.PAType != nil {
		a.PAType = *e.PAType
	}

	for _, d := range []struct {
		from *string
		to   *time.Time
	}{
		{e.DateOfBirth, &a.DOB},
		{e.GDSJoinDate, &a.GDSJoin},
		{e.MTSJoinDate, &a.MTSJoin},
		{e.PostmanJoinDate, &a.PostmanJoin},
		{e.PAJoinDate, &a.PAJoin},
		{e.LSGJoinDate, &a.LSGJoin},
		{e.IPJoinDate, &a.IPJoin},
	} {
		t, err := toDate(d.from)
		if err != nil {
			return Applicant{}, errors.New("a stored date is invalid")
		}
		*d.to = t
	}

	if a.DOB.IsZero() {
		return Applicant{}, errors.New("date of birth is missing, please edit the employee")
	}

	return a, nil
}

// GET /api/eligibility?id=E1&vy=2027&cutoff=2026-12-28
func eligibilityHandler(w http.ResponseWriter, r *http.Request) {

	setCORSHeaders(w, r)

	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	fail := func(status int, message string) {
		writeJSON(w, status, map[string]string{"error": message})
	}

	if r.Method != http.MethodGet {
		fail(http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	query := r.URL.Query()
	id := strings.TrimSpace(query.Get("id"))
	vy, err := strconv.Atoi(query.Get("vy"))
	if id == "" || err != nil || vy < 2000 || vy > 2100 {
		fail(http.StatusBadRequest, "Enter a valid employee ID and vacancy year")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	employee, err := scanEmployee(dbpool.QueryRow(ctx,
		`SELECT `+employeeColumns+` FROM employees WHERE employee_id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{
			"error": "Employee details not available. Please add the employee first.",
			"code":  "EMPLOYEE_NOT_FOUND",
		})
		return
	}
	if err != nil {
		log.Println("Error fetching employee:", err)
		fail(http.StatusInternalServerError, "Unable to fetch employee")
		return
	}

	applicant, err := toApplicant(employee)
	if err == nil {
		cutoff := query.Get("cutoff")
		applicant.AccountantCutOff, err = toDate(&cutoff)
	}

	var results []Result
	if err == nil {
		results, err = Check(applicant, vy)
	}
	if err != nil {
		fail(http.StatusBadRequest, err.Error())
		return
	}

	lines := Sentences(applicant, vy, results)
	if applicant.CurrentPost == PASA && applicant.AccountantCutOff.IsZero() {
		lines = append(lines, "PO & RMS Accountant exam was not checked: no cut-off date entered.")
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{"lines": lines})
}