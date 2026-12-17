import { fileURLToPath } from "node:url";
import { defineConfig } from "vitest/config";

// テストが Go と共通の期待値ファイル（リポジトリ直下の testdata など）を import するため、リポジトリのルートを許可する。
const REPOSITORY_ROOT = fileURLToPath(new URL("..", import.meta.url));

export default defineConfig({
  server: {
    fs: {
      allow: [REPOSITORY_ROOT],
    },
  },
  test: {
    environment: "jsdom",
    setupFiles: ["./src/test/setup.ts"],
  },
});
