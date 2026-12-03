package handler

import (
	"database/sql"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/andtho89/ttpg/internal/db"
	"github.com/andtho89/ttpg/internal/pkg/response"
	"github.com/gin-gonic/gin"
)

type busReportSummary struct {
	TotalEntry  int   `json:"total_entry"`
	TotalLunas  int   `json:"total_lunas"`
	TotalGratis int   `json:"total_gratis_24j"`
	TotalBelum  int   `json:"total_belum_bayar"`
	TotalNominal int64 `json:"total_nominal"`
}

type busReportRow struct {
	Key          string `json:"key"`
	TotalEntry   int    `json:"total_entry"`
	TotalLunas   int    `json:"total_lunas"`
	TotalGratis  int    `json:"total_gratis_24j"`
	TotalBelum   int    `json:"total_belum_bayar"`
	TotalNominal int64  `json:"total_nominal"`
}

func busReportFilters(c *gin.Context) (string, []any, string, int, int, bool) {
	where := ""
	args := []any{}
	if v := strings.TrimSpace(c.Query("tanggal_from")); v != "" {
		t, err := time.Parse("2006-01-02", v)
		if err != nil {
			response.Error(c, http.StatusBadRequest, "tanggal_from harus YYYY-MM-DD", nil)
			return "", nil, "", 0, 0, false
		}
		where += " AND e.jam_masuk >= ?"
		args = append(args, t.Format("2006-01-02 00:00:00"))
	}
	if v := strings.TrimSpace(c.Query("tanggal_to")); v != "" {
		t, err := time.Parse("2006-01-02", v)
		if err != nil {
			response.Error(c, http.StatusBadRequest, "tanggal_to harus YYYY-MM-DD", nil)
			return "", nil, "", 0, 0, false
		}
		where += " AND e.jam_masuk < ?"
		args = append(args, t.AddDate(0, 0, 1).Format("2006-01-02 00:00:00"))
	}
	if v := strings.TrimSpace(c.Query("nopol")); v != "" {
		where += " AND UPPER(e.nopol) = ?"
		args = append(args, strings.ToUpper(v))
	}
	if v := strings.TrimSpace(c.Query("id_po")); v != "" {
		where += " AND e.id_po = ?"
		args = append(args, v)
	}
	if v := strings.TrimSpace(c.Query("trayek_id")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			response.Error(c, http.StatusBadRequest, "trayek_id harus angka positif", nil)
			return "", nil, "", 0, 0, false
		}
		where += " AND e.trayek_main_id = ?"
		args = append(args, n)
	}
	if v := strings.TrimSpace(c.Query("status_bayar")); v != "" {
		where += " AND e.status_bayar = ?"
		args = append(args, v)
	}

	groupBy := strings.ToLower(strings.TrimSpace(c.Query("group_by")))
	if groupBy == "" {
		groupBy = "nopol"
	}
	switch groupBy {
	case "nopol", "po", "trayek", "metode", "status", "none":
	default:
		response.Error(c, http.StatusBadRequest, "group_by harus nopol/po/trayek/metode/status/none", nil)
		return "", nil, "", 0, 0, false
	}

	page, limit := 1, 100
	if v := strings.TrimSpace(c.Query("page")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			response.Error(c, http.StatusBadRequest, "page harus angka positif", nil)
			return "", nil, "", 0, 0, false
		}
		page = n
	}
	if v := strings.TrimSpace(c.Query("limit")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 1000 {
			response.Error(c, http.StatusBadRequest, "limit harus 1-1000", nil)
			return "", nil, "", 0, 0, false
		}
		limit = n
	}
	return where, args, groupBy, page, limit, true
}

func BusReportRetribusi(c *gin.Context) {
	if db.BusDB == nil {
		response.Error(c, http.StatusServiceUnavailable, "Database bus masuk belum tersedia", nil)
		return
	}
	where, args, groupBy, page, limit, ok := busReportFilters(c)
	if !ok {
		return
	}
	from := " FROM ttpg_bus_masuk.bus_entries e " +
		"LEFT JOIN (SELECT id_entry, MAX(metode) AS metode, SUM(nominal) AS total_bayar " +
		"FROM ttpg_bus_masuk.bus_payments WHERE status='paid' GROUP BY id_entry) p ON p.id_entry=e.id " +
		"WHERE 1=1" + where
	agg := "COUNT(*) AS total_entry, " +
		"COALESCE(SUM(CASE WHEN e.status_bayar='lunas' THEN 1 ELSE 0 END),0) AS total_lunas, " +
		"COALESCE(SUM(CASE WHEN e.status_bayar='gratis_24j' THEN 1 ELSE 0 END),0) AS total_gratis, " +
		"COALESCE(SUM(CASE WHEN e.status_bayar='belum_bayar' THEN 1 ELSE 0 END),0) AS total_belum, " +
		"COALESCE(SUM(p.total_bayar),0) AS total_nominal "

	var summary busReportSummary
	if err := db.DB.QueryRow("SELECT "+agg+from, args...).Scan(
		&summary.TotalEntry, &summary.TotalLunas, &summary.TotalGratis, &summary.TotalBelum, &summary.TotalNominal,
	); err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal menghitung laporan", nil)
		return
	}

	keyExpr := "e.nopol"
	switch groupBy {
	case "po":
		keyExpr = "COALESCE(e.id_po,'')"
	case "trayek":
		keyExpr = "COALESCE(e.trayek_kode,'')"
	case "metode":
		keyExpr = "COALESCE(NULLIF(e.metode_bayar,''),p.metode,'')"
	case "status":
		keyExpr = "e.status_bayar"
	case "none":
		keyExpr = "''"
	}
	groupSQL := ""
	if groupBy != "none" {
		groupSQL = " GROUP BY grp"
	}
	rowArgs := append([]any{}, args...)
	rowArgs = append(rowArgs, limit, (page-1)*limit)
	rows, err := db.DB.Query("SELECT "+keyExpr+" AS grp, "+agg+from+groupSQL+" ORDER BY total_entry DESC, grp ASC LIMIT ? OFFSET ?", rowArgs...)
	if err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal mengambil laporan", nil)
		return
	}
	defer rows.Close()
	data := make([]busReportRow, 0)
	exportRows := make([][]any, 0)
	for rows.Next() {
		var r busReportRow
		var key sql.NullString
		if err := rows.Scan(&key, &r.TotalEntry, &r.TotalLunas, &r.TotalGratis, &r.TotalBelum, &r.TotalNominal); err != nil {
			response.Error(c, http.StatusInternalServerError, "Gagal membaca laporan", nil)
			return
		}
		if key.Valid {
			r.Key = key.String
		}
		data = append(data, r)
		exportRows = append(exportRows, []any{r.Key, r.TotalEntry, r.TotalLunas, r.TotalGratis, r.TotalBelum, r.TotalNominal})
	}

	totalRows := 0
	if groupBy == "none" {
		if summary.TotalEntry > 0 {
			totalRows = 1
		}
	} else {
		countSQL := "SELECT COUNT(*) FROM (SELECT " + keyExpr + " AS grp" + from + groupSQL + ") t"
		_ = db.DB.QueryRow(countSQL, args...).Scan(&totalRows)
	}
	totalPages := 0
	if totalRows > 0 {
		totalPages = (totalRows + limit - 1) / limit
	}
	if ReportExport(c, c.Query("format"), "laporan-retribusi-bus", "Bus Masuk", []string{"Group", "Total Entry", "Lunas", "Gratis 24 Jam", "Belum Bayar", "Nominal"}, exportRows) {
		return
	}
	response.Success(c, http.StatusOK, "Laporan retribusi bus", gin.H{
		"group_by": groupBy,
		"summary":  summary,
		"data":     data,
	}, &response.Pagination{Page: page, Limit: limit, Total: totalRows, TotalPages: totalPages})
}
