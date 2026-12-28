# <img src="internal/library/favicon.svg" width="32" height="32" alt=""> Kinframe

[![CI](https://github.com/rim-buei/kinframe/actions/workflows/ci.yml/badge.svg)](https://github.com/rim-buei/kinframe/actions/workflows/ci.yml)
[![最新タグ](https://img.shields.io/github/v/tag/rim-buei/kinframe?sort=semver&label=version)](https://github.com/rim-buei/kinframe/tags)
[![MIT License](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
[English](README.md)

**写真アプリはそれぞれ。家族のアルバムはひとつ。**

Kinframe は、自分の AWS アカウントに家族の写真や動画を残せるオープンソースのウェブアプリです。
旅行のあと、家族それぞれがスマホのブラウザからお気に入りを同じアルバムに追加。
誰かが機種変更しても、Google フォトや iCloud 写真を整理しても、家族の原本は S3 に残ります。

[デプロイ手順](docs/terraform.md) · [機能一覧](#機能一覧) · [保存料の目安](#保存料の目安) · [使い方](docs/library.md)

![PC のライトモードで表示したアルバム検索欄と一覧、スマホのダークモードで開いたアルプスの旅](docs/images/hero-ja.jpg)

## 何年分の思い出も、気軽に見返せる

今年の動画はすぐに再生できるまま、古いアルバムの原本だけを S3 Glacier Deep Archive に自動で移せます。
**写真のプレビューと動画の静止画はいつでも閲覧できます。** 原本が必要になったらアルバム単位で復元できます。

<details>
<summary>Glacier Deep Archive に保管したアルバムの画面を見る</summary>

![復元前でも写真4枚と動画の静止画を閲覧できる「親子でキャンプ」の画面](docs/images/archive-ja.jpg)

</details>

保存料は使った分だけ。Kinframe 独自の総容量の上限や、人数に応じた利用料はありません。

## 保存料の目安

**原本が 200 GB から 250 GB に増えたら？** Google One と iCloud+ は、どちらも月額 2.99 ドルから 9.99 ドルに上がります。
Kinframe で追加の 50 GB にかかる月額保存料は、**Glacier Instant Retrieval で約 0.26 ドル、Deep Archive で約 0.11 ドル**です。

![保存容量と米国の月額料金。250 GB では Instant Retrieval が 1.29 ドル、Deep Archive が 0.54 ドル、Google One と iCloud+ はそれぞれ 9.99 ドル。](docs/images/storage-costs.svg)

Kinframe は米国東部（バージニア北部）の **S3 保存料のみ**、Google One と iCloud+ は原本が収まる最も安い掲載プランの米国月額料金です。
オレンジの破線と紫の実線が重なる区間は同額です。S3 は原本をすべて同じクラスに保管し、プレビュー用に原本の 5% 分を S3 Standard に追加した試算です。
Instant Retrieval の原本はすぐに利用でき、Deep Archive の原本は復元後に利用できます。リクエスト、取り出し、転送などの AWS 料金は別途かかります。

<details>
<summary>50 GB から 12 TB までの月額料金を見る（米ドル）</summary>

| 原本の容量 | Instant Retrieval | Deep Archive | Google One | iCloud+ |
| --- | ---: | ---: | ---: | ---: |
| 50 GB | $0.26 | $0.11 | $1.99 | $0.99 |
| 100 GB | $0.52 | $0.21 | $1.99 | $2.99 |
| 200 GB | $1.03 | $0.43 | $2.99 | $2.99 |
| 250 GB | $1.29 | $0.54 | $9.99 | $9.99 |
| 500 GB | $2.58 | $1.07 | $9.99 | $9.99 |
| 1 TB | $5.15 | $2.14 | $9.99 | $9.99 |
| 2 TB | $10.30 | $4.28 | $9.99 | $9.99 |
| 3 TB | $15.45 | $6.42 | $19.99 | $29.99 |
| 5 TB | $25.75 | $10.70 | $19.99 | $29.99 |
| 6 TB | $30.90 | $12.84 | — | $29.99 |
| 12 TB | $61.80 | $25.68 | — | $59.99 |

定額プランにはストレージ以外のサービスも含まれます。Google One は 5 TB までのプランを比較対象とし、対象外の容量は「—」で示しています。

</details>

[計算方法と東京リージョンの料金、Glacier 各クラスの比較](docs/operations.md#storage-examples)

米国料金 · [Google One](https://one.google.com/about/plans?gl=US&hl=en-US) · [Google One 200 GB](https://apps.apple.com/us/app/google-one/id1451784328) · [iCloud+](https://support.apple.com/en-us/108047) · [Amazon S3](https://aws.amazon.com/s3/pricing/)

## 機能一覧

| 機能 | できること |
| --- | --- |
| 取り込み | 写真・動画・ZIP の一括アップロード。HEIC やパノラマ写真にも対応 |
| 閲覧 | アルバム名のインクリメンタルサーチ、撮影日順の無限スクロール、撮影機種の表示 |
| 整理 | カバーの設定、日付単位の選択、最大200件の一括移動・撮影日時の編集 |
| 共有 | Google ログイン、メンバーごとの権限設定、短縮リンクの発行と解除（アルバム全体は無期限、選択共有は14日間） |
| 保存・復元 | スマホでの原本保存、PC での ZIP ダウンロード、削除後30日以内の復元 |
| アーカイブ | スペース・アルバム別の使用量表示、Glacier の3クラスから選べる自動アーカイブ |
| 個人設定 | 日本語・英語、ライト・ダーク・端末に合わせる設定をアカウントごとに保存 |

## アーキテクチャ

Go 製の2つの関数が ARM64 の AWS Lambda で動作します。写真や動画はブラウザと S3 の間で直接転送し、プレビュー生成やアーカイブはバックグラウンドで処理します。

```mermaid
flowchart LR
    Browser --> Edge["CloudFront + API Gateway"] --> Web["Web Lambda"]
    Browser <-->|Signed transfers| S3[("Private S3")]
    Web <--> DB[("DynamoDB")]
    Web --> Queue["SQS"]
    S3 -->|Upload via EventBridge| Queue
    Queue --> Worker["Worker Lambda"]
    Worker <--> S3
    Worker <--> DB
```

[構成の詳細](docs/serverless.md) · [運用とバックアップ](docs/operations.md) · [開発への参加](CONTRIBUTING.md)

## はじめ方

[AWS アカウント](deploy/iam/README.md)と [Google OAuth クライアント](docs/serverless.md#login-secret)を用意し、
[Terraform でデプロイ](docs/terraform.md)します。スペースを作成したら、家族を招待しましょう。

[MIT License](LICENSE) · [スクリーンショットの写真の出典](docs/images/README.md)
