package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/fatih/color"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Employee struct {
	ID          int64   `json:"id"`
	EmpName     string  `json:"empName"`
	Designation string  `json:"designation"`
	Salary      float64 `json:"salary"`
}

// Global PostgreSQL connection pool
var dbpool *pgxpool.Pool

// CORS configuration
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

// GET and POST employees
func employeeHandler(w http.ResponseWriter, r *http.Request) {

	setCORSHeaders(w, r)

	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	switch r.Method {

	case http.MethodGet:

		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()

		rows, err := dbpool.Query(ctx, `
			SELECT id, emp_name, designation, salary
			FROM employees
			ORDER BY id
		`)

		if err != nil {
			log.Println("Error fetching employees:", err)
			http.Error(w, `{"error":"Unable to fetch employees"}`, http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		var employees []Employee

		for rows.Next() {
			var employee Employee

			err := rows.Scan(
				&employee.ID,
				&employee.EmpName,
				&employee.Designation,
				&employee.Salary,
			)

			if err != nil {
				log.Println("Error scanning employee:", err)
				http.Error(w, `{"error":"Unable to read employee data"}`, http.StatusInternalServerError)
				return
			}

			color.Blue("employee :%v", employee)
			employees = append(employees, employee)
			color.Yellow("employees :%v", employees)
		}

		if err := rows.Err(); err != nil {
			log.Println("Error reading rows:", err)
			http.Error(w, `{"error":"Unable to read employee records"}`, http.StatusInternalServerError)
			return
		}

		if employees == nil {
			employees = []Employee{}
		}

		json.NewEncoder(w).Encode(employees)

	case http.MethodPost:

		var newEmployee Employee

		err := json.NewDecoder(r.Body).Decode(&newEmployee)
		if err != nil {
			http.Error(w, `{"error":"Invalid JSON"}`, http.StatusBadRequest)
			return
		}

		if newEmployee.EmpName == "" ||
			newEmployee.Designation == "" ||
			newEmployee.Salary <= 0 {

			http.Error(w, `{"error":"Please provide valid employee details"}`, http.StatusBadRequest)
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()

		err = dbpool.QueryRow(ctx, `
			INSERT INTO employees (emp_name, designation, salary)
			VALUES ($1, $2, $3)
			RETURNING id, emp_name, designation, salary
		`,
			newEmployee.EmpName,
			newEmployee.Designation,
			newEmployee.Salary,
		).Scan(
			&newEmployee.ID,
			&newEmployee.EmpName,
			&newEmployee.Designation,
			&newEmployee.Salary,
		)

		if err != nil {
			log.Println("Error inserting employee:", err)
			http.Error(w, `{"error":"Unable to add employee"}`, http.StatusInternalServerError)
			return
		}

		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(newEmployee)

	default:

		http.Error(w, `{"error":"Method not allowed"}`, http.StatusMethodNotAllowed)
	}
}

// PUT and DELETE employees
func updateEmployeeHandler(w http.ResponseWriter, r *http.Request) {

	setCORSHeaders(w, r)

	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	idString := strings.TrimPrefix(r.URL.Path, "/api/employees/")
	id, err := strconv.ParseInt(idString, 10, 64)

	if err != nil || id <= 0 {
		http.Error(w, `{"error":"Invalid employee ID"}`, http.StatusBadRequest)
		return
	}

	switch r.Method {

	case http.MethodPut:

		var updatedEmployee Employee

		err := json.NewDecoder(r.Body).Decode(&updatedEmployee)
		if err != nil {
			http.Error(w, `{"error":"Invalid JSON"}`, http.StatusBadRequest)
			return
		}

		if updatedEmployee.EmpName == "" ||
			updatedEmployee.Designation == "" ||
			updatedEmployee.Salary <= 0 {

			http.Error(w, `{"error":"Please provide valid employee details"}`, http.StatusBadRequest)
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()

		err = dbpool.QueryRow(ctx, `
			UPDATE employees
			SET emp_name = $1,
				designation = $2,
				salary = $3
			WHERE id = $4
			RETURNING id, emp_name, designation, salary
		`,
			updatedEmployee.EmpName,
			updatedEmployee.Designation,
			updatedEmployee.Salary,
			id,
		).Scan(
			&updatedEmployee.ID,
			&updatedEmployee.EmpName,
			&updatedEmployee.Designation,
			&updatedEmployee.Salary,
		)

		if err != nil {
			log.Println("Error updating employee:", err)
			http.Error(w, `{"error":"Employee not found or update failed"}`, http.StatusNotFound)
			return
		}

		json.NewEncoder(w).Encode(updatedEmployee)

	case http.MethodDelete:

		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()

		commandTag, err := dbpool.Exec(ctx, `
			DELETE FROM employees
			WHERE id = $1
		`, id)

		if err != nil {
			log.Println("Error deleting employee:", err)
			http.Error(w, `{"error":"Unable to delete employee"}`, http.StatusInternalServerError)
			return
		}

		if commandTag.RowsAffected() == 0 {
			http.Error(w, `{"error":"Employee not found"}`, http.StatusNotFound)
			return
		}

		json.NewEncoder(w).Encode(map[string]string{
			"message": "Employee deleted successfully",
		})

	default:

		http.Error(w, `{"error":"Method not allowed"}`, http.StatusMethodNotAllowed)
	}
}

func main() {

	// Read PostgreSQL connection string
	dbURL := os.Getenv("EMS_DB_URL")

	if dbURL == "" {
		log.Fatal("EMS_DB_URL environment variable is not set")
	}

	// Create database connection
	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	var err error

	dbpool, err = pgxpool.New(ctx, dbURL)
	if err != nil {
		log.Fatal("Unable to create database connection:", err)
	}
	defer dbpool.Close()

	// Verify database connection
	if err := dbpool.Ping(ctx); err != nil {
		log.Fatal("Unable to connect to PostgreSQL:", err)
	}

	log.Println("Successfully connected to PostgreSQL!")

	// Register API routes
	http.HandleFunc("/api/employees", employeeHandler)
	http.HandleFunc("/api/employees/", updateEmployeeHandler)

	port := os.Getenv("PORT")

	if port == "" {
		port = "8080"
	}

	log.Println("Go API running on port:", port)

	err = http.ListenAndServe(":"+port, nil)
	if err != nil {
		log.Fatal(err)
	}
}
