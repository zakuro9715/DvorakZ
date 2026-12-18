Translated from [/docs/testing.md](/docs/testing.md)

# テスト

## 方針

### カバレッジ

- Go の文カバレッジは、全体で 90% 以上を目指します。
- 各プルリクエストで追加または変更したコードについては、Go の文カバレッジ 100% を目指します。

## テストライブラリ

### API

```
go doc -all testing/env
```

### DSL

メソッドのキーイベントを記述するための共通 DSL です。

```
# コメント
a:down # キーを押す
a:up   # キーを離す
a      # `key:down key:up` と同じ
C-a    # `ctrl:down a:down a:up ctrl:up` と同じ
0x30   # 16 進数のスキャンコード
100ms  # 指定時間だけシミュレーションの時計を進める（例：100ms、1s。入力のみ）
exit   # キーボードの終了を期待する（出力の最後のトークンのみ）

a b c  # イベントは空白で区切る
```

キーのタップの前に、大文字の接頭辞 `C-`（Ctrl）、`S-`（Shift）、`M-`（Alt）を使用します。たとえば、`C-S-a` は Ctrl と Shift を押し、A をタップしてから Shift と Ctrl を離します。複数のトークンにわたって押し続ける必要があるキーの組み合わせには、明示的なイベントを使用します。

終了アクションが実行されたことを確認するには、期待される出力の末尾に `exit` を使用します。その時点で環境は入力処理を停止し、`ReleaseAll` を呼び出して、まだ押されている合成キーをすべて解放します。`ReleaseAll` が生成した解放イベントだけが、正規のキー名のアルファベット順で `exit` の前に並べられます。遅延アクションの解放イベントは通常の順序を維持します。終了後に再度シミュレーションを行うには、新しい環境を使用します。

## 統合テスト

- `/examples` にはテスト可能な例が含まれます。あくまで例です。
- `/tests` には設定に基づくキーボードの動作の統合テストが含まれます。境界ケースを含め、できるだけ多くのケースを網羅します。
- [/config/tests](/config/tests) には設定の解析と検証の統合テストが含まれます。境界ケースを含め、できるだけ多くのケースを網羅します。

### 動作テスト

再利用可能な動作テストランナーは [/testing/behavior/behavior.go](/testing/behavior/behavior.go) で提供されます。TOML のフィクスチャを含む `fs.FS` を渡します。

```go
import (
	"embed"
	"testing"

	"github.com/zakuro9715/DvorakZ/testing/behavior"
)

//go:embed *.toml
var fixtures embed.FS

func TestConfig(t *testing.T) {
	behavior.Run(t, fixtures)
}
```

- `# Input:` の後に、DSL で入力イベントを記述します。
- `# Output:` の後に、変更されずに通過するイベントも含めて、DSL で期待されるイベントを記述します。
- DSL の各行の先頭に `# ` を付けます。イベントのないセクションは空のままにできます。

```toml
[global]
remaps = { 'a' = 'b', 'b' = 'a' }

# Input:
# a b c d

# Output:
# b a c d
```

```toml
[global.remaps]
a = [{ keys = 'b' }, '10ms', 'exit']

# Input:
# a:down 10ms

# Output:
# b:down b:up exit
```

### 設定エラーのテスト

[/config/tests](/config/tests) に `.toml` ファイルを追加します。`# Output:` の後に CLI の出力をそのまま配置し、各行の先頭に `# ` を付けます。出力のインデントは維持します。

```toml
[global]
remaps = { "1" = 2 }

# Output:
# [sample.toml:2, 18]: invalid remap destination: expected string, table, or array, got number
#    2 | remaps = { "1" = 2 }
#      |                  ^
```

## HTML カバレッジ

```sh
task test.cov
open coverage/index.html
```

## E2E テスト

```sh
task test.e2e
```
