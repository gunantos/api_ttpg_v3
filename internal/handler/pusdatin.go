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

type pusdatinTujuan struct {
	ID           int    `json:"id"`
	Tujuan       string `json:"tujuan"`
	NamaTerminal string `json:"nama_terminal"`
}

type pusdatinTrayek struct {
	ID         int            `json:"id"`
	KodeTrayek string         `json:"kode_trayek"`
	Asal       pusdatinTujuan `json:"asal"`
	Tujuan     pusdatinTujuan `json:"tujuan"`
	Rute       string         `json:"rute"`
}

type pusdatinPO struct {
	IDPO   string `json:"id_po"`
	NamaPO string `json:"nama_po"`
}

type pusdatinBus struct {
	Nopol string `json:"nopol"`
}

type pusdatinRow struct {
	ID           int             `json:"id"`
	Kode         string          `json:"kode"`
	Tanggal      string          `json:"tanggal"`
	Jam          string          `json:"jam"`
	Status       string          `json:"status"`
	PNP          int             `json:"pnp"`
	RetribusiBus *int            `json:"retribusi_bus,omitempty"`
	Jadwal       *string         `json:"jadwal,omitempty"`
	Gate         *string         `json:"gate,omitempty"`
	PO           pusdatinPO      `json:"po"`
	Trayek       pusdatinTrayek  `json:"trayek"`
	Bus          pusdatinBus     `json:"bus"`
}

func pusdatinFilters(c *gin.Context) (string, []any, int, int, bool) {
	where := " WHERE 1=1"
	args := []any{}

	if v := strings.TrimSpace(c.Query("tanggal_from")); v != "" {
		t, err := time.Parse("2006-01-02", v)
		if err != nil {
			response.Error(c, http.StatusBadRequest, "tanggal_from harus YYYY-MM-DD", nil)
			return "", nil, 0, 0, false
		}
		where += " AND r.tanggal >= ?"
		args = append(args, t.Format("2006-01-02 00:00:00"))
	}
	if v := strings.TrimSpace(c.Query("tanggal_to")); v != "" {
		t, err := time.Parse("2006-01-02", v)
		if err != nil {
			response.Error(c, http.StatusBadRequest, "tanggal_to harus YYYY-MM-DD", nil)
			return "", nil, 0, 0, false
		}
		where += " AND r.tanggal < ?"
		args = append(args, t.AddDate(0, 0, 1).Format("2006-01-02 00:00:00"))
	}
	if v := strings.TrimSpace(c.Query("id_po")); v != "" {
		where += " AND r.id_po = ?"
		args = append(args, v)
	}
	if v := strings.TrimSpace(c.Query("trayek_id")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			response.Error(c, http.StatusBadRequest, "trayek_id harus angka positif", nil)
			return "", nil, 0, 0, false
		}
		where += " AND r.trayek_id = ?"
		args = append(args, n)
	}
	if v := strings.ToUpper(strings.TrimSpace(c.Query("nopol"))); v != "" {
		where += " AND UPPER(b.nopol) = ?"
		args = append(args, v)
	}

	page, limit := 1, 100
	if v := strings.TrimSpace(c.Query("page")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			response.Error(c, http.StatusBadRequest, "page harus angka positif", nil)
			return "", nil, 0, 0, false
		}
		page = n
	}
	if v := strings.TrimSpace(c.Query("limit")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 1000 {
			response.Error(c, http.StatusBadRequest, "limit harus 1-1000", nil)
			return "", nil, 0, 0, false
		}
		limit = n
	}
	return where, args, page, limit, true
}

func pusdatinRun(c *gin.Context, arrival bool) {
	if db.DB == nil {
		response.Error(c, http.StatusServiceUnavailable, "Database ttpg belum tersedia", nil)
		return
	}
	table := "terminal_retribusi"
	if !arrival {
		table = "terminal_jadwal"
	}
	from := "FROM ttpg." + table + " r " +
		"LEFT JOIN ttpg.terminal_trayek_main t ON t.id = r.trayek_id " +
		"LEFT JOIN ttpg.tbl_tujuan ta ON ta.id_tujuan = t.asal " +
		"LEFT JOIN ttpg.tbl_tujuan tu ON tu.id_tujuan = t.tujuan " +
		"LEFT JOIN ttpg.tbl_po p ON p.id_po = r.id_po " +
		"LEFT JOIN ttpg.tbl_bus b ON b.kode = r.kode "
	where, args, page, limit, ok := pusdatinFilters(c)
	if !ok {
		return
	}

	var total int
	if err := db.DB.QueryRow("SELECT COUNT(*) "+from+where, args...).Scan(&total); err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal menghitung data pusdatin", nil)
		return
	}

	extras := "r.retribusi_bus, NULL, NULL"
	if !arrival {
		extras = "NULL, r.jadwal, COALESCE(r.gate,'')"
	}
	selectSQL := "SELECT r.id, COALESCE(r.kode,''), r.tanggal, " +
		"COALESCE(TIME_FORMAT(r.jam,'%H:%i:%s'),''), r.status, r.pnp, " + extras + ", " +
		"COALESCE(r.id_po,''), COALESCE(p.nama_po,''), " +
		"COALESCE(t.id,0), COALESCE(t.kode_trayek,''), " +
		"COALESCE(t.asal,0), COALESCE(ta.tujuan,''), COALESCE(ta.nama_terminal,''), " +
		"COALESCE(t.tujuan,0), COALESCE(tu.tujuan,''), COALESCE(tu.nama_terminal,''), " +
		"COALESCE(t.rute,''), COALESCE(b.nopol,'') " +
		from + where + " ORDER BY r.tanggal DESC, r.jam DESC, r.id DESC LIMIT ? OFFSET ?"
	queryArgs := append([]any{}, args...)
	queryArgs = append(queryArgs, limit, (page-1)*limit)
	rows, err := db.DB.Query(selectSQL, queryArgs...)
	if err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal mengambil data pusdatin", nil)
		return
	}
	defer rows.Close()

	data := make([]pusdatinRow, 0)
	for rows.Next() {
		var e pusdatinRow
		var tanggal sql.NullTime
		var retribusi sql.NullInt64
		var jadwal, gate sql.NullString
		var trayekID, asalID, tujuanID int
		err := rows.Scan(
			&e.ID, &e.Kode, &tanggal, &e.Jam, &e.Status, &e.PNP,
			&retribusi, &jadwal, &gate,
			&e.PO.IDPO, &e.PO.NamaPO,
			&trayekID, &e.Trayek.KodeTrayek,
			&asalID, &e.Trayek.Asal.Tujuan, &e.Trayek.Asal.NamaTerminal,
			&tujuanID, &e.Trayek.Tujuan.Tujuan, &e.Trayek.Tujuan.NamaTerminal,
			&e.Trayek.Rute, &e.Bus.Nopol,
		)
		if err != nil {
			response.Error(c, http.StatusInternalServerError, "Gagal membaca data pusdatin", nil)
			return
		}
		if tanggal.Valid {
			e.Tanggal = tanggal.Time.Format("2006-01-02 15:04:05")
		}
		if retribusi.Valid {
			v := int(retribusi.Int64)
			e.RetribusiBus = &v
		}
		if jadwal.Valid {
			v := jadwal.String
			e.Jadwal = &v
		}
		if gate.Valid {
			v := gate.String
			e.Gate = &v
		}
		e.Trayek.ID = trayekID
		e.Trayek.Asal.ID = asalID
		e.Trayek.Tujuan.ID = tujuanID
		data = append(data, e)
	}

	totalPages := 0
	if total > 0 {
		totalPages = (total + limit - 1) / limit
	}
	message := "Data kedatangan bus"
	if !arrival {
		message = "Data keberangkatan bus"
	}
	response.Success(c, http.StatusOK, message, data, &response.Pagination{
		Page: page, Limit: limit, Total: total, TotalPages: totalPages,
	})
}

func PusdatinKedatangan(c *gin.Context)   { pusdatinRun(c, true) }
func PusdatinKeberangkatan(c *gin.Context) { pusdatinRun(c, false) }
