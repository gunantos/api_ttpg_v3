package handler

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"net/http"
	"path/filepath"

	"github.com/andtho89/ttpg/internal/pkg/response"
	"github.com/gin-gonic/gin"
	"github.com/xuri/excelize/v2"
)

func reportFilename(name, ext string) string {
	base := filepath.Base(name)
	if base == "." || base == "/" || base == "" {
		base = "laporan"
	}
	return base + "." + ext
}

func reportRowsToCSV(rows [][]any) [][]string {
	out := make([][]string, 0, len(rows))
	for _, row := range rows {
		line := make([]string, 0, len(row))
		for _, v := range row {
			if v == nil {
				line = append(line, "")
				continue
			}
			line = append(line, fmt.Sprint(v))
		}
		out = append(out, line)
	}
	return out
}

func ReportExport(c *gin.Context, format, name, sheet string, headers []string, rows [][]any) bool {
	switch format {
	case "csv":
		var buf bytes.Buffer
		w := csv.NewWriter(&buf)
		_ = w.Write(headers)
		_ = w.WriteAll(reportRowsToCSV(rows))
		c.Header("Content-Type", "text/csv; charset=utf-8")
		c.Header("Content-Disposition", "attachment; filename=\""+reportFilename(name, "csv")+"\"")
		c.Data(http.StatusOK, "text/csv; charset=utf-8", buf.Bytes())
		return true
	case "xlsx":
		f := excelize.NewFile()
		defer f.Close()
		index, err := f.NewSheet(sheet)
		if err != nil {
			response.Error(c, http.StatusInternalServerError, "Gagal membuat sheet", nil)
			return true
		}
		f.SetActiveSheet(index)
		_ = f.DeleteSheet("Sheet1")
		_ = f.SetSheetRow(sheet, "A1", &headers)
		for i, row := range rows {
			cell, err := excelize.CoordinatesToCellName(1, i+2)
			if err != nil {
				break
			}
			_ = f.SetSheetRow(sheet, cell, &row)
		}
		var buf bytes.Buffer
		if err := f.Write(&buf); err != nil {
			response.Error(c, http.StatusInternalServerError, "Gagal membuat XLSX", nil)
			return true
		}
		c.Header("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
		c.Header("Content-Disposition", "attachment; filename=\""+reportFilename(name, "xlsx")+"\"")
		c.Data(http.StatusOK, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", buf.Bytes())
		return true
	default:
		return false
	}
}
