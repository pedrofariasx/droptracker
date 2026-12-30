package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/csv"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxImportBodyBytes = 1 << 20 // 1 MiB
	maxImportRows      = 1000
)

type importRowResult struct {
	Line   int    `json:"line"`
	Email  string `json:"email"`
	Name   string `json:"name"`
	Store  string `json:"store"`
	Code   string `json:"code"`
	Status string `json:"status"` // valid, already_linked, duplicate_in_file, error
	Error  string `json:"error,omitempty"`
}

type parsedImport struct {
	totalRows     int
	validRows     int
	errorRows     int
	newCustomers  int
	newWatches    int
	alreadyLinked int
	rows          []importRowResult
}

func parseCSVRows(raw string) ([][]string, error) {
	cleaned := strings.TrimPrefix(raw, "\uFEFF")
	cleaned = strings.ReplaceAll(cleaned, "\r\n", "\n")
	cleaned = strings.ReplaceAll(cleaned, "\r", "\n")
	if strings.TrimSpace(cleaned) == "" {
		return nil, errors.New("CSV vazio.")
	}
	headerLine, _, _ := strings.Cut(cleaned, "\n")
	comma := ','
	if strings.Count(headerLine, ";") > strings.Count(headerLine, ",") {
		comma = ';'
	}
	r := csv.NewReader(bytes.NewBufferString(cleaned))
	r.Comma = comma
	r.FieldsPerRecord = -1
	r.TrimLeadingSpace = true
	var out [][]string
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, errors.New("CSV malformado. Verifique aspas e separadores.")
		}
		empty := true
		for _, field := range rec {
			if strings.TrimSpace(field) != "" {
				empty = false
				break
			}
		}
		if empty && len(out) > 0 {
			continue
		}
		out = append(out, rec)
		if len(out) > maxImportRows+1 {
			return nil, errors.New("O CSV excede o limite de 1.000 linhas de dados.")
		}
	}
	if len(out) == 0 {
		return nil, errors.New("CSV vazio.")
	}
	return out, nil
}

func evaluateImport(ctx context.Context, q queryRowCapable, rawCSV string) (*parsedImport, error) {
	records, err := parseCSVRows(rawCSV)
	if err != nil {
		return nil, err
	}
	header := records[0]
	colIdx := map[string]int{"email": -1, "name": -1, "store": -1, "code": -1}
	for i, h := range header {
		key := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\uFEFF")))
		switch key {
		case "email", "e-mail":
			if colIdx["email"] != -1 {
				return nil, errors.New("Coluna email duplicada no cabeçalho.")
			}
			colIdx["email"] = i
		case "name", "nome":
			if colIdx["name"] != -1 {
				return nil, errors.New("Coluna name duplicada no cabeçalho.")
			}
			colIdx["name"] = i
		case "store", "loja":
			if colIdx["store"] != -1 {
				return nil, errors.New("Coluna store duplicada no cabeçalho.")
			}
			colIdx["store"] = i
		case "code", "codigo", "código":
			if colIdx["code"] != -1 {
				return nil, errors.New("Coluna code duplicada no cabeçalho.")
			}
			colIdx["code"] = i
		case "":
			return nil, errors.New("Cabeçalho com coluna vazia.")
		default:
			return nil, errors.New("Coluna desconhecida no cabeçalho: use apenas email, name, store e code.")
		}
	}
	if colIdx["email"] == -1 || colIdx["name"] == -1 || colIdx["code"] == -1 {
		return nil, errors.New("Cabeçalho deve conter as colunas obrigatórias: email, name e code (store é opcional).")
	}
	dataRows := records[1:]
	if len(dataRows) == 0 {
		return nil, errors.New("Nenhuma linha de dados encontrada após o cabeçalho.")
	}
	if len(dataRows) > maxImportRows {
		return nil, errors.New("O CSV excede o limite de 1.000 linhas de dados.")
	}

	// Cache existing customers and watch counts/links cleanly within tx/db.
	type custInfo struct {
		id         int
		watchCount int
		codes      map[string]bool
	}
	existing := make(map[string]*custInfo)
	seenNewCustomers := make(map[string]bool)
	plannedWatches := make(map[string]int) // email -> planned new watches
	type pair struct{ email, code string }
	seenPairs := make(map[pair]bool)

	res := &parsedImport{
		totalRows: len(dataRows),
		rows:      make([]importRowResult, 0, len(dataRows)),
	}

	getField := func(rec []string, idx int) string {
		if idx < 0 || idx >= len(rec) {
			return ""
		}
		return strings.TrimSpace(rec[idx])
	}

	for i, rec := range dataRows {
		lineNum := i + 2
		if len(rec) > len(header) {
			res.errorRows++
			res.rows = append(res.rows, importRowResult{
				Line:   lineNum,
				Status: "error",
				Error:  "Quantidade de colunas excede o cabeçalho.",
			})
			continue
		}
		email := normalizeEmail(getField(rec, colIdx["email"]))
		name := getField(rec, colIdx["name"])
		store := getField(rec, colIdx["store"])
		code := strings.ToUpper(getField(rec, colIdx["code"]))

		row := importRowResult{
			Line:  lineNum,
			Email: email,
			Name:  name,
			Store: store,
			Code:  code,
		}

		if !validEmail(email) || strings.ContainsAny(email, "\r\n") {
			row.Status = "error"
			row.Error = "E-mail inválido."
			res.errorRows++
			res.rows = append(res.rows, row)
			continue
		}
		if !trackingCode.MatchString(code) {
			row.Status = "error"
			row.Error = "Código de rastreamento inválido."
			res.errorRows++
			res.rows = append(res.rows, row)
			continue
		}
		if utf8.RuneCountInString(store) > 120 || len(store) > 120 || strings.ContainsAny(store, "\r\n") {
			row.Status = "error"
			row.Error = "Nome da loja deve ter no máximo 120 caracteres."
			res.errorRows++
			res.rows = append(res.rows, row)
			continue
		}

		info, cached := existing[email]
		if !cached {
			var cid int
			err := q.QueryRowContext(ctx, `SELECT id FROM customers WHERE email=?`, email).Scan(&cid)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return nil, err
			}
			if err == nil {
				codes := make(map[string]bool)
				rowsDB, err := q.QueryContext(ctx, `SELECT code FROM tracking_watches WHERE customer_id=?`, cid)
				if err != nil {
					return nil, err
				}
				for rowsDB.Next() {
					var c string
					if err := rowsDB.Scan(&c); err != nil {
						_ = rowsDB.Close()
						return nil, err
					}
					codes[c] = true
				}
				if err := rowsDB.Err(); err != nil {
					_ = rowsDB.Close()
					return nil, err
				}
				_ = rowsDB.Close()
				info = &custInfo{id: cid, watchCount: len(codes), codes: codes}
			}
			existing[email] = info
		}

		if info == nil {
			if len(name) < 2 || len(name) > 120 || strings.ContainsAny(name, "\r\n") {
				row.Status = "error"
				row.Error = "Nome obrigatório (2 a 120 caracteres) para novo cliente."
				res.errorRows++
				res.rows = append(res.rows, row)
				continue
			}
		} else if name != "" && (len(name) < 2 || len(name) > 120 || strings.ContainsAny(name, "\r\n")) {
			row.Status = "error"
			row.Error = "Nome deve ter entre 2 e 120 caracteres."
			res.errorRows++
			res.rows = append(res.rows, row)
			continue
		}

		p := pair{email: email, code: code}
		if seenPairs[p] {
			row.Status = "duplicate_in_file"
			row.Error = "Par e-mail + código repetido neste CSV."
			res.errorRows++
			res.rows = append(res.rows, row)
			continue
		}
		seenPairs[p] = true

		if info != nil && info.codes[code] {
			row.Status = "already_linked"
			res.alreadyLinked++
			res.validRows++
			res.rows = append(res.rows, row)
			continue
		}

		currentCount := 0
		if info != nil {
			currentCount = info.watchCount
		}
		if currentCount+plannedWatches[email]+1 > 100 {
			row.Status = "error"
			row.Error = "Limite de 100 códigos vinculados por cliente excedido."
			res.errorRows++
			res.rows = append(res.rows, row)
			continue
		}

		if info == nil && !seenNewCustomers[email] {
			seenNewCustomers[email] = true
			res.newCustomers++
		}
		plannedWatches[email]++
		res.newWatches++
		res.validRows++
		row.Status = "valid"
		res.rows = append(res.rows, row)
	}

	return res, nil
}

type queryRowCapable interface {
	queryer
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (a *adminServer) importPreview(w http.ResponseWriter, r *http.Request, _ administrator) {
	var in struct {
		CSV string `json:"csv"`
	}
	if !payloadLimit(w, r, &in, maxImportBodyBytes) {
		return
	}
	var parsed *parsedImport
	var parseErr error
	err := a.transact(r.Context(), func(tx *sql.Tx) error {
		parsed, parseErr = evaluateImport(r.Context(), tx, in.CSV)
		if parseErr != nil {
			return nil
		}
		return nil
	})
	if err != nil {
		databaseFailure(w)
		return
	}
	if parseErr != nil {
		problem(w, 400, parseErr.Error())
		return
	}
	reply(w, 200, map[string]any{
		"totalRows":     parsed.totalRows,
		"validRows":     parsed.validRows,
		"errorRows":     parsed.errorRows,
		"newCustomers":  parsed.newCustomers,
		"newWatches":    parsed.newWatches,
		"alreadyLinked": parsed.alreadyLinked,
		"rows":          parsed.rows,
	})
}

func (a *adminServer) importCommit(w http.ResponseWriter, r *http.Request, u administrator) {
	var in struct {
		CSV string `json:"csv"`
	}
	if !payloadLimit(w, r, &in, maxImportBodyBytes) {
		return
	}
	ctx := r.Context()
	now := time.Now().Unix()
	var parsed *parsedImport
	var parseErr error
	var createdCustomers, createdWatches, skipped int
	var validationFailed bool

	err := a.transact(ctx, func(tx *sql.Tx) error {
		parsed, parseErr = evaluateImport(ctx, tx, in.CSV)
		if parseErr != nil {
			return nil
		}
		if parsed.errorRows > 0 {
			validationFailed = true
			return nil
		}
		customerIDs := make(map[string]int)
		for _, row := range parsed.rows {
			if row.Status == "already_linked" {
				skipped++
				continue
			}
			cid, ok := customerIDs[row.Email]
			if !ok {
				err := tx.QueryRowContext(ctx, `SELECT id FROM customers WHERE email=?`, row.Email).Scan(&cid)
				if errors.Is(err, sql.ErrNoRows) {
					if err := tx.QueryRowContext(ctx, `INSERT INTO customers(name,email,store,active,created) VALUES(?,?,?,1,?) ON CONFLICT(email) DO NOTHING RETURNING id`,
						row.Name, row.Email, row.Store, now).Scan(&cid); err != nil {
						if errors.Is(err, sql.ErrNoRows) {
							if err := tx.QueryRowContext(ctx, `SELECT id FROM customers WHERE email=?`, row.Email).Scan(&cid); err != nil {
								return err
							}
						} else {
							return err
						}
					} else {
						createdCustomers++
					}
				} else if err != nil {
					return err
				}
				customerIDs[row.Email] = cid
			}
			var wid int
			err := tx.QueryRowContext(ctx, `INSERT INTO tracking_watches(customer_id,code) VALUES(?,?) ON CONFLICT(customer_id,code) DO NOTHING RETURNING id`, cid, row.Code).Scan(&wid)
			if errors.Is(err, sql.ErrNoRows) {
				skipped++
			} else if err != nil {
				return err
			} else {
				createdWatches++
			}
		}
		return audit(ctx, tx, u.Email, "customer_import", createdWatches, 200)
	})
	if err != nil {
		databaseFailure(w)
		return
	}
	if parseErr != nil {
		problem(w, 400, parseErr.Error())
		return
	}
	if validationFailed {
		reply(w, 422, map[string]any{
			"erro": "Corrija os erros nas linhas do CSV antes de confirmar a importação.",
			"rows": parsed.rows,
		})
		return
	}
	reply(w, 200, map[string]any{
		"createdCustomers": createdCustomers,
		"createdWatches":   createdWatches,
		"skipped":          skipped,
	})
}
