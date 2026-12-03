#!/bin/bash
set -u
BASE=${BASE:-http://127.0.0.1:3082}
KEY=${KEY:-12345}
PASS=0
FAIL=0

req() {
  local name="$1" method="$2" path="$3" expected="$4"; shift 4
  local code
  code=$(curl -s -o /tmp/opencode/pk_last.json -w '%{http_code}' -m 15 -X "$method" "$BASE$path" -H "X-API-Key: $KEY" "$@")
  if [ "$code" = "$expected" ]; then PASS=$((PASS+1)); echo "OK  $name ($code)"; else FAIL=$((FAIL+1)); echo "FAIL $name expected $expected got $code"; cat /tmp/opencode/pk_last.json; echo; fi
}
ja() {
  local name="$1" expr="$2"
  local result
  result=$(python3 -c "import json;d=json.load(open('/tmp/opencode/pk_last.json'));print('yes' if ($expr) else 'no')" 2>/dev/null)
  if [ "$result" = "yes" ]; then PASS=$((PASS+1)); echo "OK  $name"; else FAIL=$((FAIL+1)); echo "FAIL $name: $expr"; cat /tmp/opencode/pk_last.json; echo; fi
}
field() { python3 -c "import json;print(json.load(open('/tmp/opencode/pk_last.json'))['data']['$1'])"; }
public() {
  local name="$1" path="$2" expected="$3" out="$4"
  local code
  code=$(curl -s -o "$out" -w '%{http_code}' -m 15 "$BASE$path")
  if [ "$code" = "$expected" ]; then PASS=$((PASS+1)); echo "OK  $name ($code)"; else FAIL=$((FAIL+1)); echo "FAIL $name expected $expected got $code"; fi
}

echo "=== Bus parkir smoke test ($BASE) ==="
req "Entry parkir terdaftar" POST /bus/parkir/entries/start 200 -H 'Content-Type: application/json' -d '{"nopol":"B 1234 ABC","petugas":"uji"}'
ja "  terdaftar" "d['data']['terdaftar'] == True"
ja "  butuh bayar" "d['data']['butuh_bayar'] == True"
ID=$(field entry_id)
TOKEN=$(field token_qr)

req "Bayar tunai" POST /bus/parkir/entries/$ID/pay/cash 200
req "Detail lunas" GET /bus/parkir/entries/$ID 200
ja "  status lunas" "d['data']['entry']['status_bayar'] == 'lunas'"
req "Scan gate" POST /bus/parkir/gate/scan 200 -H 'Content-Type: application/json' -d "{\"token\":\"$TOKEN\"}"
ja "  izin masuk" "d['data']['izin_masuk'] == True"
req "Exit parkir" POST /bus/parkir/entries/$ID/exit 200
ja "  status keluar" "d['data']['status'] == 'keluar'"
ja "  durasi hari" "d['data']['durasi_hari'] >= 0"

req "Entry emoney" POST /bus/parkir/entries/start 200 -H 'Content-Type: application/json' -d '{"nopol":"B 1234 ABC","petugas":"uji"}'
ID2=$(field entry_id)
req "Webhook emoney" POST /bus/parkir/webhooks/payment 200 -H 'Content-Type: application/json' -d "{\"entry_id\":$ID2,\"method\":\"emoney\",\"amount\":\"10000\",\"card_no\":\"EMONY-1\",\"status\":\"paid\"}"
req "Detail emoney" GET /bus/parkir/entries/$ID2 200
ja "  kartu tersimpan" "any(p.get('nomor_kartu')=='EMONY-1' for p in d['data']['payments'])"

req "Koreksi nopol" PUT /bus/parkir/entries/$ID2/nopol 200 -H 'Content-Type: application/json' -d '{"nopol":"b 9999 zzz"}'
ja "  jadi tidak terdaftar" "d['data']['terdaftar'] == False"

req "Entry gratis 24 jam" POST /bus/parkir/entries/start 200 -H 'Content-Type: application/json' -d '{"nopol":"B 1234 ABC","petugas":"uji"}'
ja "  gratis" "d['data']['status_bayar'] == 'gratis_24j'"

req "Laporan parkir" GET /bus/parkir/reports/retribusi 200
ja "  summary" "d['data']['summary']['total_entry'] >= 3"
req "Laporan group metode" GET "/bus/parkir/reports/retribusi?group_by=metode" 200
ja "  group metode" "d['data']['group_by'] == 'metode'"
req "Laporan invalid group" GET "/bus/parkir/reports/retribusi?group_by=asal" 400
req "Export CSV" GET "/bus/parkir/reports/retribusi?format=csv" 200
req "Export XLSX" GET "/bus/parkir/reports/retribusi?format=xlsx" 200
req "List entries" GET /bus/parkir/entries 200
req "Status nopol" GET /bus/parkir/status/B%201234%20ABC 200
req "Log gate" GET /bus/parkir/gate/$ID/events 200
public "Struk 88mm" /bus/parkir/receipt/$ID 200 /tmp/opencode/pk_struk.html
if grep -q "Bukti Pembayaran Retribusi Parkir Bus" /tmp/opencode/pk_struk.html; then PASS=$((PASS+1)); echo "OK  header struk"; else FAIL=$((FAIL+1)); echo "FAIL header struk"; fi

echo "=== Hasil: PASS=$PASS FAIL=$FAIL ==="
[ "$FAIL" -eq 0 ]
