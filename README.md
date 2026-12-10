# delivery-management-api
配送管理と会計基盤のバックエンド（Go / Temporal / Connect RPC）

設計：[docs/design.md](docs/design.md)　ロードマップ：[docs/roadmap.md](docs/roadmap.md)

## 開発

Go（mise で入れる）・buf・Temporal CLI を使う。次の 3 つを別々の端末で動かす。

```sh
temporal server start-dev   # Temporal。データはメモリにだけ持つ
go run ./cmd/worker
go run ./cmd/api            # http://localhost:8080
```

試すとき：`curl -H 'Content-Type: application/json' -d '{"key":{"payeeId":"p-001","closingDate":"2026-12-31"}}' localhost:8080/admin.v1.PayoutService/StartPayout`

proto を変えたら `buf generate` で `gen/` を作り直す。テストは `go test ./...`。待ち受けポート・Temporal の接続先・API を呼んでよい画面の URL は、環境変数 `PORT`・`TEMPORAL_ADDRESS`・`ALLOWED_ORIGINS` で変えられる。
