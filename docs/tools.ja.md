Translated from [/docs/tools.md](/docs/tools.md)

# ツール

ツールは `cmd/tools` ディレクトリにあります。

## gocov2lcov

Go のテストカバレッジプロファイルを LCOV の行カバレッジに変換します。

```sh
go run ./cmd/tools/gocov2lcov coverage.out lcov.info
```

## loc

Go パッケージごとに、実装コード、テスト、フィクスチャの行数を表示します。

```sh
go run ./cmd/tools/loc
```

リポジトリのルートから `task loc.record` を実行すると、日時付きの記録が
[/website/loc-history.jsonl](/website/loc-history.jsonl) に追記されます。
ウェブサイトの行数ページでは、コミットされた記録の推移を表示します。

## ベンチマーク履歴

リポジトリのルートから `task bench.record` を実行すると、ダッシュボード用の
ベンチマークスイートを実行し、日時付きの記録を
[/website/benchmark-history.jsonl](/website/benchmark-history.jsonl) に追記します。
ダッシュボードには、1 操作あたりの時間、バイト数、割り当て回数を表示します。
初期表示では全ベンチマークを積み上げ、個別のベンチマークも選択できます。
比較できる結果を得るには、同じマシンと Go ツールチェーンで記録してください。
