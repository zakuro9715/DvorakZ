import { readFileSync } from 'node:fs'
import { defineLoader } from 'vitepress'

export default defineLoader({
  watch: ['./benchmark-history.jsonl'],
  load(files) {
    return files
      .flatMap((file) => readFileSync(file, 'utf8').split(/\r?\n/))
      .filter((line) => line.trim())
      .map((line) => JSON.parse(line))
  },
})
