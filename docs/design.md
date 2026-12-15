# 設計メモ

配送管理（受注・配車・配送・完了報告）と、その上に乗る会計基盤（請求・外注への支払い・仕訳）の設計。

- 規模は小さい（年商は多いときで 2 億円程度）。Temporal を使うのは、Temporal を学ぶことが目的だから
- 画面は [delivery-management-web](https://github.com/6igtree/delivery-management-web)
- 実在する取引先名・料金・個人情報は入れない

## 全体の構成

```mermaid
flowchart LR
  staff[社内・経理] --> admin[admin SPA]
  driver[ドライバー] --> drv[driver SPA]
  shipper[荷主] --> shp[shipper SPA]
  admin -- Connect RPC --> api
  drv -- Connect RPC --> api
  shp -- Connect RPC --> api
  subgraph aws[AWS]
    api[api]
    worker[worker]
    rds[(PostgreSQL)]
  end
  api --> rds
  api -- Signal / Update / Query --> temporal[Temporal]
  worker --> temporal
  worker --> rds
  worker -- CSV --> acct[会計ソフト]
```

| 部分 | 役割 |
|---|---|
| api | 画面向けの API。承認などの操作は Workflow に渡す |
| worker | 請求・外注への支払い・会計 CSV 連携の Workflow と、イベントから仕訳を作る処理 |
| ledger | 仕訳を持つサブレジャー（補助元帳） |
| 会計ソフト | 総勘定元帳・決算。集計した仕訳を CSV で受け取る |
| 給与ソフト | 社員の給与 |

## 配送

受注・配送・運行のデータの形と、配送の状態は [受注と配送の仕様](spec-orders.md) にまとめている。

- 配送の状態は DB に持つ。状態の移り方は 1 か所で決め、画面や API ごとに条件を書かない
- 状態が変わったら outbox にイベントを書く。完了とキャンセルが仕訳のもとになる
- Temporal は、待つことが要る部分だけに使う（定期便から受注を作る処理、予定の時間を過ぎても完了しない配送の見張り、再配達の手順）
- 配車は、最初は社内の人が手で割り当てる

## 帳簿

```mermaid
flowchart LR
  ev[配送のイベント] --> j[仕訳] --> agg[集計] --> csv[会計 CSV] --> gl[会計ソフト]
```

- 仕訳は追記のみ。訂正は赤黒
- 同じイベントから仕訳を 2 回作らない
- 請求額は仕訳から作る（お金の出どころを 1 か所にする）
- 締めた期間は書き換えない

## Workflow

| Workflow | 流れ |
|---|---|
| 外注への支払い | 締め → 計算 → 承認 → 支払通知書 → 相手の確認 → 振込 |
| 荷主への請求 | 締め → 請求書 → 承認 → 送付 → 入金待ち → 督促 → 消込 |
| 会計 CSV 連携 | 集計 → CSV 出力 → 経理が取り込み → 合計の一致を確認 |
| 配送の見張り | 予定の時間まで待つ → 完了していなければ知らせる |
| 再配達 | 不在 → 荷主か受取人と日時を決める → 配車し直す |

- 締め日は取引先ごとに違うので、毎日動かして、その日が締め日の取引先だけを処理する
- 二重払いと二重請求は、Workflow ID と重複防止キーで防ぐ

## データ

```mermaid
erDiagram
  SHIPPER ||--o{ ORDER : ""
  ORDER ||--|{ DELIVERY : ""
  TRIP ||--o{ DELIVERY : ""
  DRIVER ||--o{ TRIP : ""
  VEHICLE ||--o{ TRIP : ""
  DRIVER ||--o{ PAYEE : ""
  PAYEE ||--o{ EXPENSE : ""
  JOURNAL_ENTRY ||--|{ JOURNAL_LINE : ""
```

荷主（SHIPPER）、受注（ORDER）、配送（DELIVERY）、運行（TRIP）、ドライバー（DRIVER）、車両（VEHICLE）、支払先（PAYEE）、立替金（EXPENSE）、仕訳（JOURNAL_ENTRY / JOURNAL_LINE）。

- ドライバーと支払先を分ける。同じ人が外注から社員に変わることがあるため
- 金額は円の整数で持つ

## 画面・API

- 画面はサーバーを持たない SPA（Vite + React + TanStack Router、pnpm）。社内用・ドライバー用・荷主用の 3 つ
- API は Connect RPC。使う人ごとに service を分ける
- ドライバー用と荷主用の API では、誰なのかをログインの情報からだけ取る

## インフラ

AWS（ECS Fargate、RDS、Cognito、S3 + CloudFront）。Temporal は Temporal Cloud か自前運用か未定。

## 決まっていないこと

- 不在のあとの再配達の決め方、配車のあとの変更の扱い（[受注と配送の仕様](spec-orders.md)）
- 配車を自動で行うか
- 料金の決まり方（仮：受注のときに配送ごとに税抜の運賃を入れる）
- 売上をいつ計上するか、勘定科目（仮：配送の完了日に 売掛金 ／ 売上高。消費税は請求書ごとに計算する）
- 入金と振込の手段
- 会計ソフト・給与ソフト
- 立替金の消費税の扱い

## 守る法令・制度

取適法・フリーランス新法（60 日以内の支払い）、インボイス制度、電子帳簿保存法。
