# delivery-management-api
配送管理と会計基盤のバックエンド（Go / Temporal / Connect RPC）

設計：[docs/design.md](docs/design.md)　ロードマップ：[docs/roadmap.md](docs/roadmap.md)

## 開発

Go（mise で入れる）・buf・Temporal CLI・Docker を使う。最初に DB を起動して表を作る。

```sh
docker compose up -d --wait   # Postgres。止めてもデータは残る
go tool goose -dir db/migrations postgres postgres://delivery:delivery@localhost:5432/delivery up   # 表を作る
```

次の 3 つを別々の端末で動かす。

```sh
temporal server start-dev   # Temporal。データはメモリにだけ持つ
go run ./cmd/worker
go run ./cmd/api            # http://localhost:8080
```

試すとき：`curl -H 'Content-Type: application/json' -d '{"key":{"payeeId":"p-001","closingDate":"2026-12-31"}}' localhost:8080/admin.v1.PayoutService/StartPayout`

画面を確かめるときは `go run ./cmd/seed` で、今日（日本時間）の忙しい 1 日分の架空のデータを開発用の DB に入れる。日付は `-date 2026-12-11` で変えられ、同じ日付でもう一度動かすとその日の分を入れ直す。ただし、その日の配送がもう仕訳になっていると入れ直せない（仕訳は消せない）。そのときは `-reset` を付けると、先に仕訳も含めてすべての表を空にする。手元の DB `delivery` 以外には書き込まない。

worker は、配送の状態が変わるたびに outbox の表に書かれるイベントを読み、配送の完了から仕訳を作る。運賃を売掛金と売上高に、完了した日（日本時間）の日付で載せる。仕訳は `ledger` スキーマの表に追記だけで持つ。見るときは `curl -H 'Content-Type: application/json' -d '{"dateFrom":"2026-12-01","dateTo":"2026-12-31"}' localhost:8080/admin.v1.LedgerService/ListJournalEntries`。仕訳にできなかったイベントは、outbox の `error` に理由を残して飛ばす。原因を直してから、そのイベントの `processed_at` と `error` を空にすると、もう一度処理する。

定期便から受注を作る処理は、worker が起動するときに登録する Temporal の Schedule `recurring-orders` が毎日 0 時 10 分（日本時間）に動かし、今日から 7 日分を作る。すぐ動かすときは `temporal schedule trigger --schedule-id recurring-orders`。seed は架空の定期便も 3 件入れる。

proto を変えたら `buf generate` で `gen/` を作り直す。表を変えるときは `db/migrations` にファイルを足し、上の goose のコマンドで反映する。`db/migrations` か `db/queries` の SQL を変えたら `go tool sqlc generate` で `db/` を作り直す。テストは DB を起動してから `go test ./...`。テストは同じ Postgres に別の DB `delivery_test` を作って表も作るので、開発用の DB `delivery` には書き込まない。待ち受けポート・DB の接続先・Temporal の接続先・API を呼んでよい画面の URL は、環境変数 `PORT`・`DATABASE_URL`・`TEMPORAL_ADDRESS`・`ALLOWED_ORIGINS` で変えられる。
