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
