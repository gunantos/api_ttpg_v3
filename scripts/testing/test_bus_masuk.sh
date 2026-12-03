#!/bin/bash
set -u
BASE=${BASE:-http://127.0.0.1:3082}
KEY=${KEY:-dev-key-123}
PASS=0
FAIL=0

req() {
  local name="$1" method="$2" path="$3" expected="$4"; shift 4
  local code
  code=$(curl -s -o /tmp/opencode/bus_last.json -w '%{http_code}' -m 15 -X "$method" "$BASE$path" -H "X-API-Key: $KEY" "$@")
  if [ "$code" = "$expected" ]; then PASS=$((PASS+1)); echo "OK  $name ($code)"; else FAIL=$((FAIL+1)); echo "FAIL $name expected $expected got $code"; cat /tmp/opencode/bus_last.json; echo; fi
}

ja() {
  local name="$1" expr="$2"
  local result
  result=$(python3 -c "import json;d=json.load(open('/tmp/opencode/bus_last.json'));print('yes' if ($expr) else 'no')" 2>/dev/null)
  if [ "$result" = "yes" ]; then PASS=$((PASS+1)); echo "OK  $name"; else FAIL=$((FAIL+1)); echo "FAIL $name: $expr"; cat /tmp/opencode/bus_last.json; echo; fi
}

field() { python3 -c "import json;print(json.load(open('/tmp/opencode/bus_last.json'))['data']['$1'])"; }

public() {
  local name="$1" method="$2" path="$3" expected="$4"; shift 4
  local code
  code=$(curl -s -o /tmp/opencode/bus_last.html -w '%{http_code}' -m 15 -X "$method" "$BASE$path" "$@")
  if [ "$code" = "$expected" ]; then PASS=$((PASS+1)); echo "OK  $name ($code)"; else FAIL=$((FAIL+1)); echo "FAIL $name expected $expected got $code"; fi
}

echo "=== Bus masuk smoke test ($BASE) ==="
req "GET config" GET /bus/config 200
ja "  tarif 10000" "any(c['key_configs']=='tarif' and c['value_configs']=='10000' for c in d['data'])"

req "Entry bus terdaftar" POST /bus/entries/start 200 -H 'Content-Type: application/json' -d '{"nopol":"B 1234 ABC","petugas":"uji"}'
ja "  terdaftar" "d['data']['terdaftar'] == True"
ja "  asal Jakarta" "d['data']['asal'] == 'Jakarta'"
ja "  butuh bayar" "d['data']['butuh_bayar'] == True"
ID1=$(field entry_id)
TOKEN=$(field token_qr)

req "List entries" GET /bus/entries 200
ja "  ada entry" "len(d['data']) >= 1"

req "Bayar tunai" POST /bus/entries/$ID1/pay/cash 200
req "Detail lunas" GET /bus/entries/$ID1 200
ja "  status lunas" "d['data']['entry']['status_bayar'] == 'lunas'"

req "Scan token buka gate" POST /bus/entries/$ID1/scan 200 -H 'Content-Type: application/json' -d "{\"token\":\"$TOKEN\"}"
ja "  izin masuk" "d['data']['izin_masuk'] == True"
req "Scan token salah" POST /bus/entries/$ID1/scan 403 -H 'Content-Type: application/json' -d '{"token":"salah"}'

req "Entry emoney (mainless)" POST /bus/entries/start 200 -H 'Content-Type: application/json' -d '{"nopol":"B 1234 ABC","petugas":"uji"}'
ID2=$(field entry_id)
req "Push sukses emoney" POST /bus/webhooks/payment 200 -H 'Content-Type: application/json' -d "{\"event\":\"payment_success\",\"entry_id\":$ID2,\"method\":\"emoney\",\"amount\":\"10000\",\"card_no\":\"EMONY-1\",\"status\":\"paid\"}"
req "Detail emoney lunas" GET /bus/entries/$ID2 200
ja "  kartu tersimpan" "any(p.get('nomor_kartu')=='EMONY-1' for p in d['data']['payments'])"

req "Exit bus" POST /bus/entries/$ID2/exit 200
ja "  status keluar" "d['data']['status'] == 'keluar'"

req "Entry ke-3 (masih 24 jam)" POST /bus/entries/start 200 -H 'Content-Type: application/json' -d '{"nopol":"B 1234 ABC","petugas":"uji"}'
ja "  gratis 24 jam" "d['data']['status_bayar'] == 'gratis_24j'"
ja "  tidak butuh bayar" "d['data']['butuh_bayar'] == False"

req "Entry nopol tak terdaftar" POST /bus/entries/start 200 -H 'Content-Type: application/json' -d '{"nopol":"B 9999 ZZZ","petugas":"uji"}'
ja "  terdaftar false" "d['data']['terdaftar'] == False"
ja "  keterangan" "d['data']['keterangan'] == 'tidak terdaftar'"
ID_UNREG=$(field entry_id)
req "Koreksi nopol" PUT /bus/entries/$ID_UNREG/nopol 200 -H 'Content-Type: application/json' -d '{"nopol":"b 1234 abc"}'
ja "  nopol baru" "d['data']['nopol_baru'] == 'B 1234 ABC'"
ja "  jadi terdaftar" "d['data']['terdaftar'] == True"
ja "  snapshot PO" "d['data']['asal'] == 'Jakarta' and d['data']['id_po'] == 'PO001'"
req "Koreksi nopol kosong" PUT /bus/entries/$ID_UNREG/nopol 400 -H 'Content-Type: application/json' -d '{"nopol":""}'

req "Set mode calendar" POST /bus/config 200 -H 'Content-Type: application/json' -d '{"key_configs":"mode_24j","value_configs":"calendar"}'
req "Entry mode calendar" POST /bus/entries/start 200 -H 'Content-Type: application/json' -d '{"nopol":"B 1234 ABC","petugas":"uji"}'
ja "  gratis hari ini" "d['data']['status_bayar'] == 'gratis_24j'"

req "Set mode setiap_masuk" POST /bus/config 200 -H 'Content-Type: application/json' -d '{"key_configs":"mode_24j","value_configs":"setiap_masuk"}'
req "Entry setiap masuk" POST /bus/entries/start 200 -H 'Content-Type: application/json' -d '{"nopol":"B 1234 ABC","petugas":"uji"}'
ja "  tetap bayar" "d['data']['status_bayar'] == 'belum_bayar'"

req "Status by nopol" GET /bus/status/B%201234%20ABC 200
req "Log gate" GET /bus/gate/$ID1/events 200
req "Daftar pembayaran" GET /bus/payments 200

public "Struk 88mm public" GET /bus/receipt/$ID1 200
if grep -q "DISHUB PROVINSI DKI JAKARTA" /tmp/opencode/bus_last.html && grep -q "Bukti Pembayaran Retribusi Bus" /tmp/opencode/bus_last.html; then PASS=$((PASS+1)); echo "OK  header struk"; else FAIL=$((FAIL+1)); echo "FAIL header struk"; fi

req "Laporan retribusi" GET /bus/reports/retribusi 200
ja "  summary ada" "d['data']['summary']['total_entry'] >= 5 and d['data']['group_by'] == 'nopol'"
ja "  baris nopol" "any(r['key'] == 'B 1234 ABC' for r in d['data']['data'])"
req "Laporan group po" GET "/bus/reports/retribusi?group_by=po" 200
ja "  group po" "d['data']['group_by'] == 'po'"
req "Laporan group metode" GET "/bus/reports/retribusi?group_by=metode" 200
ja "  metode tunai" "any(r['key'] == 'tunai' for r in d['data']['data'])"
req "Laporan filter tanggal invalid" GET "/bus/reports/retribusi?tanggal_from=01-12-2026" 400
req "Laporan group invalid" GET "/bus/reports/retribusi?group_by=asal" 400

echo "=== Hasil: PASS=$PASS FAIL=$FAIL ==="
[ "$FAIL" -eq 0 ]
