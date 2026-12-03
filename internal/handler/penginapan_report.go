package handler

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/andtho89/ttpg/internal/db"
	"github.com/andtho89/ttpg/internal/pkg/response"
	"github.com/gin-gonic/gin"
)

type penginapanReportSummary struct {
	TotalPendapatan int64 `json:"total_pendapatan_lunas"`
	TotalPending    int   `json:"total_pending"`
	TotalCheckin    int   `json:"total_checkin"`
	TotalCheckout   int   `json:"total_checkout"`
	TotalTamu       int   `json:"total_tamu"`
	TotalKamar      int   `json:"total_kamar"`
	TotalTerisi     int   `json:"total_terisi"`
	Kapasitas       int   `json:"kapasitas"`
	OkupansiPersen  int   `json:"okupansi_persen"`
}

type penginapanReportRow struct {
	Key       string `json:"key"`
	Nominal   int64  `json:"nominal"`
	Total     int    `json:"total"`
}

func PenginapanReport(c *gin.Context) {
	if db.PenginapanDB == nil {
		response.Error(c, http.StatusServiceUnavailable, "Database penginapan belum tersedia", nil)
		return
	}
	now := time.Now()
	from := now.AddDate(0, 0, -30).Format("2006-01-02")
	to := now.Format("2006-01-02")
	if v := strings.TrimSpace(c.Query("tanggal_from")); v != "" {
		if _, err := time.Parse("2006-01-02", v); err != nil {
			response.Error(c, http.StatusBadRequest, "tanggal_from harus YYYY-MM-DD", nil)
			return
		}
		from = v
	}
	if v := strings.TrimSpace(c.Query("tanggal_to")); v != "" {
		if _, err := time.Parse("2006-01-02", v); err != nil {
			response.Error(c, http.StatusBadRequest, "tanggal_to harus YYYY-MM-DD", nil)
			return
		}
		to = v
	}
	fromT, _ := time.Parse("2006-01-02", from)
	toT, _ := time.Parse("2006-01-02", to)
	toNext := toT.AddDate(0, 0, 1)

	groupBy := strings.ToLower(strings.TrimSpace(c.Query("group_by")))
	if groupBy == "" {
		groupBy = "hari"
	}
	switch groupBy {
	case "hari", "metode", "sumber", "lokasi":
	default:
		response.Error(c, http.StatusBadRequest, "group_by harus hari/metode/sumber/lokasi", nil)
		return
	}
	page, limit := 1, 100
	if v := strings.TrimSpace(c.Query("page")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			response.Error(c, http.StatusBadRequest, "page harus angka positif", nil)
			return
		}
		page = n
	}
	if v := strings.TrimSpace(c.Query("limit")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 1000 {
			response.Error(c, http.StatusBadRequest, "limit harus 1-1000", nil)
			return
		}
		limit = n
	}

	wherePay := " WHERE p.status='lunas' AND p.paid_at >= ? AND p.paid_at < ?"
	args := []any{fromT, toNext}
	if v := strings.TrimSpace(c.Query("payment_method_id")); v != "" {
		wherePay += " AND p.payment_method_id = ?"
		args = append(args, v)
	}
	if v := strings.TrimSpace(c.Query("source_id")); v != "" {
		wherePay += " AND p.source_id = ?"
		args = append(args, v)
	}
	if v := strings.TrimSpace(c.Query("location_id")); v != "" {
		wherePay += " AND EXISTS (SELECT 1 FROM payment_guests pg JOIN guests g ON g.id=pg.guest_id JOIN rooms r ON r.id=g.room_id WHERE pg.payment_id=p.id AND r.location_id=?)"
		args = append(args, v)
	}
	if v := strings.TrimSpace(c.Query("status")); v != "" {
		wherePay = " WHERE p.status = ? AND p.paid_at >= ? AND p.paid_at < ?"
		args = []any{v, fromT, toNext}
		if v2 := strings.TrimSpace(c.Query("payment_method_id")); v2 != "" {
			wherePay += " AND p.payment_method_id = ?"
			args = append(args, v2)
		}
		if v2 := strings.TrimSpace(c.Query("source_id")); v2 != "" {
			wherePay += " AND p.source_id = ?"
			args = append(args, v2)
		}
		if v2 := strings.TrimSpace(c.Query("location_id")); v2 != "" {
			wherePay += " AND EXISTS (SELECT 1 FROM payment_guests pg JOIN guests g ON g.id=pg.guest_id JOIN rooms r ON r.id=g.room_id WHERE pg.payment_id=p.id AND r.location_id=?)"
			args = append(args, v2)
		}
	}

	var summary penginapanReportSummary
	_ = db.PenginapanDB.Raw("SELECT COALESCE(SUM(p.amount),0) FROM payments p"+wherePay, args...).Row().Scan(&summary.TotalPendapatan)
	_ = db.PenginapanDB.Raw("SELECT COUNT(*) FROM payments p WHERE p.status='pending' AND p.created_at >= ? AND p.created_at < ?", fromT, toNext).Row().Scan(&summary.TotalPending)
	_ = db.PenginapanDB.Raw("SELECT COUNT(*) FROM guests WHERE checkin_date >= ? AND checkin_date < ?", fromT, toNext).Row().Scan(&summary.TotalCheckin)
	_ = db.PenginapanDB.Raw("SELECT COUNT(*) FROM guests WHERE checkout_date >= ? AND checkout_date < ?", fromT, toNext).Row().Scan(&summary.TotalCheckout)
	_ = db.PenginapanDB.Raw("SELECT COUNT(*) FROM guests").Row().Scan(&summary.TotalTamu)
	_ = db.PenginapanDB.Raw("SELECT COUNT(*), COALESCE(SUM(current_occupants),0), COALESCE(SUM(capacity),0) FROM rooms").Row().Scan(&summary.TotalKamar, &summary.TotalTerisi, &summary.Kapasitas)
	if summary.Kapasitas > 0 {
		summary.OkupansiPersen = summary.TotalTerisi * 100 / summary.Kapasitas
	}

	selectSQL, groupSQL := "", ""
	switch groupBy {
	case "hari":
		selectSQL = "SELECT COALESCE(DATE_FORMAT(p.paid_at,'%Y-%m-%d'),'') AS grp, COALESCE(SUM(p.amount),0) AS nominal, COUNT(*) AS total FROM payments p" + wherePay
		groupSQL = " GROUP BY grp"
	case "metode":
		selectSQL = "SELECT COALESCE(pm.name,'') AS grp, COALESCE(SUM(p.amount),0) AS nominal, COUNT(*) AS total FROM payments p LEFT JOIN payment_methods pm ON pm.id=p.payment_method_id" + wherePay
		groupSQL = " GROUP BY grp"
	case "sumber":
		selectSQL = "SELECT COALESCE(ps.name,'') AS grp, COALESCE(SUM(p.amount),0) AS nominal, COUNT(*) AS total FROM payments p LEFT JOIN purchase_sources ps ON ps.id=p.source_id" + wherePay
		groupSQL = " GROUP BY grp"
	case "lokasi":
		selectSQL = "SELECT COALESCE(l.name,'') AS grp, COALESCE(SUM(pg.amount),0) AS nominal, COUNT(DISTINCT p.id) AS total FROM payments p JOIN payment_guests pg ON pg.payment_id=p.id JOIN guests g ON g.id=pg.guest_id LEFT JOIN rooms r ON r.id=g.room_id LEFT JOIN locations l ON l.id=r.location_id" + wherePay
		groupSQL = " GROUP BY grp"
	}

	countSQL := "SELECT COUNT(*) FROM (" + selectSQL + groupSQL + ") t"
	var totalRows int
	_ = db.PenginapanDB.Raw(countSQL, args...).Row().Scan(&totalRows)
	queryArgs := append([]any{}, args...)
	queryArgs = append(queryArgs, limit, (page-1)*limit)
	rowsQR, err := db.PenginapanDB.Raw(selectSQL+groupSQL+" ORDER BY nominal DESC, grp ASC LIMIT ? OFFSET ?", queryArgs...).Rows()
	if err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal mengambil laporan penginapan", []response.ErrorItem{{Code: "DB_ERROR", Detail: err.Error()}})
		return
	}
	defer rowsQR.Close()
	data := make([]penginapanReportRow, 0)
	exportRows := make([][]any, 0)
	for rowsQR.Next() {
		var r penginapanReportRow
		if err := rowsQR.Scan(&r.Key, &r.Nominal, &r.Total); err != nil {
			break
		}
		data = append(data, r)
		exportRows = append(exportRows, []any{r.Key, r.Nominal, r.Total})
	}
	if ReportExport(c, c.Query("format"), "laporan-penginapan", "Penginapan", []string{"Group", "Nominal", "Total"}, exportRows) {
		return
	}
	totalPages := 0
	if totalRows > 0 {
		totalPages = (totalRows + limit - 1) / limit
	}
	response.Success(c, http.StatusOK, "Laporan penginapan", gin.H{
		"group_by": groupBy, "tanggal_from": from, "tanggal_to": to,
		"summary": summary, "data": data,
	}, &response.Pagination{Page: page, Limit: limit, Total: totalRows, TotalPages: totalPages})
}
