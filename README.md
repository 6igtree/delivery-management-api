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

proto を変えたら `buf generate` で `gen/` を作り直す。表を変えるときは `db/migrations` にファイルを足し、上の goose のコマンドで反映する。`db/migrations` か `db/queries` の SQL を変えたら `go tool sqlc generate` で `db/` を作り直す。テストは DB を起動してから `go test ./...`。テストは同じ Postgres に別の DB `delivery_test` を作って表も作るので、開発用の DB `delivery` には書き込まない。待ち受けポート・DB の接続先・Temporal の接続先・API を呼んでよい画面の URL は、環境変数 `PORT`・`DATABASE_URL`・`TEMPORAL_ADDRESS`・`ALLOWED_ORIGINS` で変えられる。
