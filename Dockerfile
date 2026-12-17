FROM golang:1.27.4 AS build-base
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal

FROM build-base AS build
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -tags lambda.norpc -trimpath -o /out/ ./cmd/...

FROM build-base AS build-tools
COPY tools ./tools
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -trimpath -o /out/ ./tools/...

# tsc の型検査がテストの import する共通の期待値ファイルを読むため、リポジトリ上と同じ相対位置に置く
FROM node:24.17.0 AS web-build
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY testdata/workspace /src/testdata/workspace
COPY internal/workspace/orderkey/testdata /src/internal/workspace/orderkey/testdata
COPY web ./
RUN npm run build

FROM alpine:3.24 AS runtime-base

FROM runtime-base AS tools
COPY --from=build-tools /out/voiceprobe /

# 結合テスト専用。Lambda Runtime Interface Emulator を足す
FROM runtime-base AS it
COPY --from=build /out/ingress /out/worker /out/register /out/voicereporter /out/voicefailure /out/recordingfailure /
COPY --from=public.ecr.aws/lambda/provided:al2023 /usr/local/bin/aws-lambda-rie /usr/local/bin/aws-lambda-rie

# discordコマンドの登録専用
FROM runtime-base AS register
COPY --from=build /out/register /
ENTRYPOINT ["/register"]

# 本番。最後のステージなので、--target なしの docker build はこれを作る
FROM runtime-base AS runtime
COPY --from=build /out/ingress /out/worker /out/voicereporter /out/voicefailure /out/recorder /out/recordingfailure /out/webapi /out/webdeploy /
COPY --from=web-build /src/web/dist /web
