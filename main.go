package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Employee struct {
	EmployeeID      string    `json:"employee_id"`
	CurrentPost     string    `json:"current_post"`
	Education       *int16    `json:"education"`
	Community       string    `json:"community"`
	DateOfBirth     *string   `json:"date_of_birth"`
	GDSJoinDate     *string   `json:"gds_join_date"`
	MTSJoinDate     *string   `json:"mts_join_date"`
	PostmanJoinDate *string   `json:"postman_join_date"`
	PAJoinDate      *string   `json:"pa_join_date"`
	LSGJoinDate     *string   `json:"lsg_join_date"`
	IPJoinDate      *string   `json:"ip_join_date"`
	PAType          *string   `json:"pa_type"`
	IsConfirmed     bool      `json:"is_confirmed"`
	HasGoodRecord   bool      `json:"has_good_record"`
	InRMSWing       bool      `json:"in_rms_wing"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

var dbpool *pgxpool.Pool

// Allowed CORS origins
func setCORSHeaders(w http.ResponseWriter, r *http.Request) {
	origin := r.Header.Get("Origin")

	allowedOrigins := []string{
		"http://localhost:3000",
		"https://de-nextjs-frontend.vercel.app",
		"https://ceptm-indiapost.vercel.app",
	}

	for _, allowedOrigin := range allowedOrigins {
		if origin == allowedOrigin {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			break
		}
	}

	w.Header().Set("Vary", "Origin")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
	w.Header().Set("Content-Type", "application/json")
}

// Common JSON response
func writeJSON(w http.ResponseWriter, status int, data interface{}) {
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}

// Convert YYYY-MM-DD string into a PostgreSQL date value
func parseDate(field string, value *string) (interface{}, error) {
	if value == nil || strings.TrimSpace(*value) == "" {
		return nil, nil
	}

	parsedDate, err := time.Parse("2006-01-02", *value)
	if err != nil {
		return nil, fmt.Errorf("%s must be in YYYY-MM-DD format", field)
	}

	return parsedDate, nil
}

// Validate employee details
func validateEmployee(e Employee) error {

	if strings.TrimSpace(e.EmployeeID) == "" {
		return fmt.Errorf("employee_id is required")
	}

	if len(e.EmployeeID) > 20 {
		return fmt.Errorf("employee_id cannot exceed 20 characters")
	}

	allowedPosts := map[string]bool{
		"GDS":     true,
		"MTS":     true,
		"POSTMAN": true,
		"PA/SA":   true,
		"LSG+":    true,
		"IP/ASP":  true,
	}

	if !allowedPosts[e.CurrentPost] {
		return fmt.Errorf("invalid current_post")
	}

	if e.Education == nil {
		return fmt.Errorf("education is required")
	}

	switch *e.Education {
	case 0, 10, 12, 15:
	default:
		return fmt.Errorf("education must be 0, 10, 12, or 15")
	}

	allowedCommunities := map[string]bool{
		"UR":  true,
		"OBC": true,
		"SC":  true,
		"ST":  true,
	}

	if !allowedCommunities[e.Community] {
		return fmt.Errorf("invalid community")
	}

	if e.CurrentPost == "PA/SA" {
		if e.PAType == nil {
			return fmt.Errorf("pa_type is required for PA/SA")
		}

		allowedPATypes := map[string]bool{
			"PO":   true,
			"SA":   true,
			"CORO": true,
			"SBCO": true,
		}

		if !allowedPATypes[*e.PAType] {
			return fmt.Errorf("invalid pa_type")
		}
	}

	if e.CurrentPost == "GDS" && e.GDSJoinDate == nil {
		return fmt.Errorf("gds_join_date is required for GDS")
	}

	if e.CurrentPost == "MTS" && e.MTSJoinDate == nil {
		return fmt.Errorf("mts_join_date is required for MTS")
	}

	if e.CurrentPost == "POSTMAN" && e.PostmanJoinDate == nil {
		return fmt.Errorf("postman_join_date is required for POSTMAN")
	}

	if e.CurrentPost == "PA/SA" && e.PAJoinDate == nil {
		return fmt.Errorf("pa_join_date is required for PA/SA")
	}

	if e.CurrentPost == "LSG+" && e.LSGJoinDate == nil {
		return fmt.Errorf("lsg_join_date is required for LSG+")
	}

	if e.CurrentPost == "IP/ASP" && e.IPJoinDate == nil {
		return fmt.Errorf("ip_join_date is required for IP/ASP")
	}

	if e.DateOfBirth == nil {
		return fmt.Errorf("date_of_birth is required")
	}

	// Validate all supplied dates
	dates := map[string]*string{
		"date_of_birth":     e.DateOfBirth,
		"gds_join_date":     e.GDSJoinDate,
		"mts_join_date":     e.MTSJoinDate,
		"postman_join_date": e.PostmanJoinDate,
		"pa_join_date":      e.PAJoinDate,
		"lsg_join_date":     e.LSGJoinDate,
		"ip_join_date":      e.IPJoinDate,
	}

	for field, value := range dates {
		if _, err := parseDate(field, value); err != nil {
			return err
		}
	}

	return validateHierarchy(e)
}

// Treat empty strings as missing values
func clearBlanks(e *Employee) {
	for _, p := range []**string{
		&e.DateOfBirth, &e.GDSJoinDate, &e.MTSJoinDate, &e.PostmanJoinDate,
		&e.PAJoinDate, &e.LSGJoinDate, &e.IPJoinDate, &e.PAType,
	} {
		if *p != nil && strings.TrimSpace(**p) == "" {
			*p = nil
		}
	}
}

// Reject dates of higher posts and check the order of joining dates
func validateHierarchy(e Employee) error {
	level := map[string]int{
		"GDS": 1, "MTS": 2, "POSTMAN": 3, "PA/SA": 4, "LSG+": 5, "IP/ASP": 6,
	}[e.CurrentPost]

	posts := []struct {
		name  string
		level int
		value *string
	}{
		{"gds_join_date", 1, e.GDSJoinDate},
		{"mts_join_date", 2, e.MTSJoinDate},
		{"postman_join_date", 3, e.PostmanJoinDate},
		{"pa_join_date", 4, e.PAJoinDate},
		{"lsg_join_date", 5, e.LSGJoinDate},
		{"ip_join_date", 6, e.IPJoinDate},
	}

	// YYYY-MM-DD strings compare correctly as text
	previousName, previous := "date_of_birth", ""
	if e.DateOfBirth != nil {
		previous = *e.DateOfBirth
	}

	for _, p := range posts {
		if p.value == nil {
			continue
		}
		if p.level > level {
			return fmt.Errorf("%s is not allowed for %s", p.name, e.CurrentPost)
		}
		if *p.value > time.Now().Format("2006-01-02") {
			return fmt.Errorf("%s cannot be in the future", p.name)
		}
		if *p.value < previous {
			return fmt.Errorf("%s cannot be before %s", p.name, previousName)
		}
		previousName, previous = p.name, *p.value
	}

	if e.CurrentPost == "LSG+" && e.PAJoinDate == nil {
		return fmt.Errorf("pa_join_date is required for LSG+")
	}

	return nil
}

// Convert employee dates into database parameters
func employeeDateValues(e Employee) ([]interface{}, error) {

	values := make([]interface{}, 7)

	dates := []struct {
		name  string
		value *string
	}{
		{"date_of_birth", e.DateOfBirth},
		{"gds_join_date", e.GDSJoinDate},
		{"mts_join_date", e.MTSJoinDate},
		{"postman_join_date", e.PostmanJoinDate},
		{"pa_join_date", e.PAJoinDate},
		{"lsg_join_date", e.LSGJoinDate},
		{"ip_join_date", e.IPJoinDate},
	}

	for i, date := range dates {
		value, err := parseDate(date.name, date.value)
		if err != nil {
			return nil, err
		}
		values[i] = value
	}

	return values, nil
}

// Employee columns returned by PostgreSQL
const employeeColumns = `
	employee_id,
	current_post,
	education,
	community,
	date_of_birth::text,
	gds_join_date::text,
	mts_join_date::text,
	postman_join_date::text,
	pa_join_date::text,
	lsg_join_date::text,
	ip_join_date::text,
	pa_type,
	is_confirmed,
	has_good_record,
	in_rms_wing,
	created_at,
	updated_at
`

// Read employee data from a database row
func scanEmployee(row pgx.Row) (Employee, error) {
	var e Employee

	err := row.Scan(
		&e.EmployeeID,
		&e.CurrentPost,
		&e.Education,
		&e.Community,
		&e.DateOfBirth,
		&e.GDSJoinDate,
		&e.MTSJoinDate,
		&e.PostmanJoinDate,
		&e.PAJoinDate,
		&e.LSGJoinDate,
		&e.IPJoinDate,
		&e.PAType,
		&e.IsConfirmed,
		&e.HasGoodRecord,
		&e.InRMSWing,
		&e.CreatedAt,
		&e.UpdatedAt,
	)

	return e, err
}

// GET and POST employees
func employeeHandler(w http.ResponseWriter, r *http.Request) {

	setCORSHeaders(w, r)

	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	switch r.Method {

	case http.MethodGet:

		rows, err := dbpool.Query(ctx, `
			SELECT `+employeeColumns+`
			FROM employees
			ORDER BY employee_id
		`)

		if err != nil {
			log.Println("Error fetching employees:", err)
			writeJSON(w, http.StatusInternalServerError,
				map[string]string{"error": "Unable to fetch employees"})
			return
		}
		defer rows.Close()

		employees := []Employee{}

		for rows.Next() {
			employee, err := scanEmployee(rows)
			if err != nil {
				log.Println("Error scanning employee:", err)
				writeJSON(w, http.StatusInternalServerError,
					map[string]string{"error": "Unable to read employee data"})
				return
			}

			employees = append(employees, employee)
		}

		if err := rows.Err(); err != nil {
			log.Println("Error reading rows:", err)
			writeJSON(w, http.StatusInternalServerError,
				map[string]string{"error": "Unable to read employee records"})
			return
		}

		writeJSON(w, http.StatusOK, employees)

	case http.MethodPost:

		var e Employee

		if err := json.NewDecoder(r.Body).Decode(&e); err != nil {
			writeJSON(w, http.StatusBadRequest,
				map[string]string{"error": "Invalid JSON"})
			return
		}

		e.EmployeeID = strings.TrimSpace(e.EmployeeID)

		clearBlanks(&e)

		if err := validateEmployee(e); err != nil {
			writeJSON(w, http.StatusBadRequest,
				map[string]string{"error": err.Error()})
			return
		}

		dateValues, err := employeeDateValues(e)
		if err != nil {
			writeJSON(w, http.StatusBadRequest,
				map[string]string{"error": err.Error()})
			return
		}

		row := dbpool.QueryRow(ctx, `
			INSERT INTO employees (
				employee_id, current_post, education, community,
				date_of_birth, gds_join_date, mts_join_date,
				postman_join_date, pa_join_date, lsg_join_date,
				ip_join_date, pa_type, is_confirmed,
				has_good_record, in_rms_wing
			)
			VALUES (
				$1, $2, $3, $4, $5, $6, $7, $8, $9, $10,
				$11, $12, $13, $14, $15
			)
			RETURNING `+employeeColumns,
			e.EmployeeID,
			e.CurrentPost,
			e.Education,
			e.Community,
			dateValues[0],
			dateValues[1],
			dateValues[2],
			dateValues[3],
			dateValues[4],
			dateValues[5],
			dateValues[6],
			e.PAType,
			e.IsConfirmed,
			e.HasGoodRecord,
			e.InRMSWing,
		)

		createdEmployee, err := scanEmployee(row)
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				writeJSON(w, http.StatusConflict,
					map[string]string{"error": "Employee ID already exists"})
				return
			}

			log.Println("Error inserting employee:", err)
			writeJSON(w, http.StatusInternalServerError,
				map[string]string{"error": "Unable to add employee"})
			return
		}

		writeJSON(w, http.StatusCreated, createdEmployee)

	default:

		writeJSON(w, http.StatusMethodNotAllowed,
			map[string]string{"error": "Method not allowed"})
	}
}

// PUT and DELETE employees
func updateEmployeeHandler(w http.ResponseWriter, r *http.Request) {

	setCORSHeaders(w, r)

	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	employeeID := strings.TrimPrefix(r.URL.Path, "/api/employees/")

	if employeeID == "" || strings.Contains(employeeID, "/") {
		writeJSON(w, http.StatusBadRequest,
			map[string]string{"error": "Invalid employee ID"})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	switch r.Method {

	case http.MethodPut:

		var e Employee

		if err := json.NewDecoder(r.Body).Decode(&e); err != nil {
			writeJSON(w, http.StatusBadRequest,
				map[string]string{"error": "Invalid JSON"})
			return
		}

		// URL employee ID is the identifier used for the update
		e.EmployeeID = employeeID

		clearBlanks(&e)

		if err := validateEmployee(e); err != nil {
			writeJSON(w, http.StatusBadRequest,
				map[string]string{"error": err.Error()})
			return
		}

		dateValues, err := employeeDateValues(e)
		if err != nil {
			writeJSON(w, http.StatusBadRequest,
				map[string]string{"error": err.Error()})
			return
		}

		row := dbpool.QueryRow(ctx, `
			UPDATE employees
			SET
				current_post = $1,
				education = $2,
				community = $3,
				date_of_birth = $4,
				gds_join_date = $5,
				mts_join_date = $6,
				postman_join_date = $7,
				pa_join_date = $8,
				lsg_join_date = $9,
				ip_join_date = $10,
				pa_type = $11,
				is_confirmed = $12,
				has_good_record = $13,
				in_rms_wing = $14,
				updated_at = NOW()
			WHERE employee_id = $15
			RETURNING `+employeeColumns,
			e.CurrentPost,
			e.Education,
			e.Community,
			dateValues[0],
			dateValues[1],
			dateValues[2],
			dateValues[3],
			dateValues[4],
			dateValues[5],
			dateValues[6],
			e.PAType,
			e.IsConfirmed,
			e.HasGoodRecord,
			e.InRMSWing,
			employeeID,
		)

		updatedEmployee, err := scanEmployee(row)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				writeJSON(w, http.StatusNotFound,
					map[string]string{"error": "Employee not found"})
				return
			}

			log.Println("Error updating employee:", err)
			writeJSON(w, http.StatusInternalServerError,
				map[string]string{"error": "Unable to update employee"})
			return
		}

		writeJSON(w, http.StatusOK, updatedEmployee)

	case http.MethodDelete:

		commandTag, err := dbpool.Exec(ctx, `
			DELETE FROM employees
			WHERE employee_id = $1
		`, employeeID)

		if err != nil {
			log.Println("Error deleting employee:", err)
			writeJSON(w, http.StatusInternalServerError,
				map[string]string{"error": "Unable to delete employee"})
			return
		}

		if commandTag.RowsAffected() == 0 {
			writeJSON(w, http.StatusNotFound,
				map[string]string{"error": "Employee not found"})
			return
		}

		writeJSON(w, http.StatusOK,
			map[string]string{"message": "Employee deleted successfully"})

	default:

		writeJSON(w, http.StatusMethodNotAllowed,
			map[string]string{"error": "Method not allowed"})
	}
}

func main() {

	dbURL := os.Getenv("EMS_DB_URL")
	log.Println("Database URL configured:", dbURL != "")
	log.Println("dbURL:", dbURL)

	if dbURL == "" {
		log.Fatal("EMS_DB_URL environment variable is not set")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		10*time.Second,
	)
	defer cancel()

	var err error

	dbpool, err = pgxpool.New(ctx, dbURL)
	if err != nil {
		log.Fatal("Unable to create database connection:", err)
	}
	defer dbpool.Close()

	if err := dbpool.Ping(ctx); err != nil {
		log.Fatal("Unable to connect to PostgreSQL:", err)
	}

	log.Println("Successfully connected to PostgreSQL!")
	var databaseName, schemaName, searchPath string

	err = dbpool.QueryRow(ctx, `
		SELECT
			current_database(),
			current_schema(),
			current_setting('search_path')
	`).Scan(&databaseName, &schemaName, &searchPath)

	if err != nil {
		log.Fatal("Unable to identify database:", err)
	}

	log.Println("Connected Database:", databaseName)
	log.Println("Connected Schema:", schemaName)
	log.Println("Search Path:", searchPath)

	http.HandleFunc("/api/employees", employeeHandler)
	http.HandleFunc("/api/employees/", updateEmployeeHandler)

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	log.Println("Go API running on port:", port)

	if err := http.ListenAndServe(":"+port, nil); err != nil {
		log.Fatal(err)
	}
}
