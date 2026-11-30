#!/bin/bash
set -u
BASE=${BASE:-http://127.0.0.1:3082}
KEY=pusdatin-test-key
PASS=0
FAIL=0

req() {
  local name="$1" method="$2" path="$3" expected="$4"; shift 4
  local code
  code=$(curl -s -o /tmp/opencode/pus_last.json -w '%{http_code}' -m 15 -X "$method" "$BASE$path" "$@")
  if [ "$code" = "$expected" ]; then PASS=$((PASS+1)); echo "OK  $name ($code)"; else FAIL=$((FAIL+1)); echo "FAIL $name expected $expected got $code"; cat /tmp/opencode/pus_last.json; echo; fi
}

ja() {
  local name="$1" expr="$2"
  local result
  result=$(python3 -c "import json;d=json.load(open('/tmp/opencode/pus_last.json'));print('yes' if ($expr) else 'no')" 2>/dev/null)
  if [ "$result" = "yes" ]; then PASS=$((PASS+1)); echo "OK  $name"; else FAIL=$((FAIL+1)); echo "FAIL $name: $expr"; cat /tmp/opencode/pus_last.json; echo; fi
}

echo "=== Pusdatin API smoke test ($BASE) ==="
req "Tanpa key -> 401" GET /pusdatin/kedatangan 401
req "Key salah -> 401" GET /pusdatin/kedatangan 401 -H 'X-API-Key: kunci-salah'

req "Kedatangan dengan key pusdatin" GET /pusdatin/kedatangan 200 -H "X-API-Key: $KEY"
ja "  ada data" "len(d['data']) >= 2"
ja "  pagination" "d['pagination']['total'] == 2 and d['pagination']['limit'] == 100"
ja "  join PO (flat)" "d['data'][0]['id_po'] == '1' and d['data'][0]['nama_po'] == 'PO Contoh Utama'"
ja "  join trayek asal (flat)" "d['data'][0]['asal_id'] == 1 and d['data'][0]['asal'] == 'Jakarta'"
ja "  join trayek tujuan (flat)" "d['data'][0]['tujuan_id'] == 2 and d['data'][0]['tujuan'] == 'Bekasi'"
ja "  join nopol (flat)" "d['data'][0]['nopol'] == 'B 1234 ABC'"
ja "  tanpa objek po/trayek/bus" "not any(k in d['data'][0] for k in ('po','trayek','bus'))"
ja "  retribusi_bus ada" "d['data'][0]['retribusi_bus'] == 10000"

req "Filter tanggal_from" GET "/pusdatin/kedatangan?tanggal_from=2026-11-21" 200 -H "X-API-Key: $KEY"
ja "  hanya 1 baris" "len(d['data']) == 1 and d['pagination']['total'] == 1"
req "Filter tanggal_to" GET "/pusdatin/kedatangan?tanggal_to=2026-11-20" 200 -H "X-API-Key: $KEY"
ja "  hanya 1 baris" "len(d['data']) == 1"
req "Filter id_po" GET "/pusdatin/kedatangan?id_po=1" 200 -H "X-API-Key: $KEY"
ja "  2 baris" "d['pagination']['total'] == 2"
req "Filter id_po tidak ada" GET "/pusdatin/kedatangan?id_po=PO999" 200 -H "X-API-Key: $KEY"
ja "  0 baris" "d['pagination']['total'] == 0 and len(d['data']) == 0"
req "Filter trayek_id" GET "/pusdatin/kedatangan?trayek_id=1" 200 -H "X-API-Key: $KEY"
ja "  2 baris" "d['pagination']['total'] == 2"
req "Filter nopol" GET "/pusdatin/kedatangan?nopol=B%201234%20ABC" 200 -H "X-API-Key: $KEY"
ja "  nopol cocok" "d['pagination']['total'] == 2"
req "Filter nopol salah" GET "/pusdatin/kedatangan?nopol=B%200000%20ZZZ" 200 -H "X-API-Key: $KEY"
ja "  0 baris" "d['pagination']['total'] == 0"

req "Pagination page 2" GET "/pusdatin/kedatangan?page=2&limit=1" 200 -H "X-API-Key: $KEY"
ja "  page 2" "d['pagination']['page'] == 2 and d['pagination']['total_pages'] == 2 and len(d['data']) == 1"
req "Limit invalid" GET "/pusdatin/kedatangan?limit=5000" 400 -H "X-API-Key: $KEY"
req "Tanggal invalid" GET "/pusdatin/kedatangan?tanggal_from=20-11-2026" 400 -H "X-API-Key: $KEY"

req "Keberangkatan" GET /pusdatin/keberangkatan 200 -H "X-API-Key: $KEY"
ja "  ada data" "d['pagination']['total'] == 2"
ja "  field jadwal/gate" "d['data'][0].get('jadwal') is not None and d['data'][0].get('gate') is not None"
req "Keberangkatan filter nopol" GET "/pusdatin/keberangkatan?nopol=B%201234%20ABC" 200 -H "X-API-Key: $KEY"
ja "  2 baris" "d['pagination']['total'] == 2"

req "Superkey masih bisa" GET /pusdatin/kedatangan 200 -H 'X-API-Key: 12345'

echo "=== Hasil: PASS=$PASS FAIL=$FAIL ==="
[ "$FAIL" -eq 0 ]
