---
title: はじめに
nav_order: 1
---

# AI アシスタントの使い方

Discord のサーバーで使える AI アシスタント（bot）の使い方です。サーバーのチャンネルで `/` を入力し、一覧からコマンドを選んで実行します（DM では使えません）。

## 目次
{: .no_toc .text-delta }

1. TOC
{:toc}

## コマンド

| コマンド | できること |
|---|---|
| [/translate](translate.md) | 文章やファイルを翻訳する |
| [/ask](ask.md) | AI に質問する（必要なら Web 検索） |
| [/image](image.md) | 文章から図を作る |
| [/summarize](summarize.md) | チャンネルの会話を要約する |
| [/summarize-voice](summarize-voice.md) | Craig の録音を文字起こしして要約する |
| [/record-start・/record-stop・/record-optout](recording.md) | bot が録音して要約する |
| [/page・/table・/workspace](workspace.md) | ワークスペースのページと表を読む。AI に質問する |

`/help` は、コマンドの一覧とこのページへのリンクを表示します。

## 結果の公開範囲

`/translate` と `/ask` の結果は全員に見えます。`/image` と `/summarize` は公開範囲を選べます。ほかのコマンドの返信は、実行した本人にだけ見えます。

## 知っておくこと

- 実行直後は「考え中」と表示され、しばらくすると結果に置き換わります。
- 結果が 2000 文字を超えると、全文を `result.txt`（/ask と要約は `result.md`）として添付します。
- 回答が上限で途中で止まると、末尾に「（上限に達したため、途中までの結果です）」と付きます。
- 「処理に失敗しました。」と表示されたら、少し待ってから再実行してください。
- AI の回答は誤りを含むことがあります。大事な内容は確認してください。
- 入力がどこへ送られ、どこに残るかは[仕組みとデータの流れ](how-it-works.md)を参照してください。
- 入力した内容は、処理のために AWS などの外部サービスへ送ります。扱いは[プライバシーポリシー](privacy.md)を見てください。

## ソースコード

この bot のソースコードは[GitHub リポジトリ](https://github.com/shinji9774/discord-ai-assistant)で公開しています。
