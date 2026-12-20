# kinframe

[![CI](https://github.com/rim-buei/kinframe/actions/workflows/ci.yml/badge.svg)](https://github.com/rim-buei/kinframe/actions/workflows/ci.yml)
[![最新タグ](https://img.shields.io/github/v/tag/rim-buei/kinframe?sort=semver&label=version)](https://github.com/rim-buei/kinframe/tags)
[![MIT License](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
[English](README.md)

**写真アプリはそれぞれ。家族のアルバムはひとつ。**
Google フォトも iCloud 写真も、今までどおり使えます。kinframe は、家族で残したい写真と動画を自分の AWS アカウントにまとめて保管できるウェブアプリです。

[デプロイ手順](docs/terraform.md) · [保存料の目安](#保存料の目安) · [アーキテクチャ](#アーキテクチャ) · [使い方](docs/library.md)

![PC で見る家族のアルバム一覧と、スマホで開いたアルプス旅行の写真と動画](docs/images/hero.jpg)

## 家族用の保管場所を分ける理由

旅行から帰ったら、それぞれのスマホのブラウザから、お気に入りの写真を一つのアルバムへ。
アップロードが完了すれば、機種変更をしても、写真サービスを乗り換えても、個人のライブラリから写真を削除しても、家族のアルバムにはその一枚が残ります。

原本を置く AWS リージョンも、アルバムごとの保管方法も自分で選べます。
最近の動画はすぐに再生できる状態にして、昔のアルバムは保存料の安い S3 Glacier へ。家族は引き続きプレビューを見返せます。

ログインには Google アカウントを使い、原本は自分の S3 バケットに保存します。
Google フォトや iCloud 写真との自動同期はなく、家族で共有するものだけを選んでアップロードできます。

## 家族で使うアルバム

- **みんなで写真を持ち寄る。** 家族を招待し、Google アカウントでログイン。閲覧、投稿、管理の権限を一人ずつ設定できます。
- **お気に入りを共有する。** 旅行のアルバム全体も、選んだ数枚だけのページも、リンクでメンバーに送れます。選択した項目の共有リンクは14日間有効です。
- **[ZIP からまとめて取り込む。](docs/library.md#import-a-zip)** ブラウザで展開し、フォルダ内の写真・動画をひとつのアルバムに追加できます。
- **原本を手元に保存する。** スマホでは共有メニューから動画を保存でき、PC では複数のファイルを ZIP でまとめてダウンロードできます。
- **日本語と英語を切り替える。** 初期表示はブラウザの優先言語に従います。アカウントごとに言語を指定すると、別の端末にも反映されます。

スペースのメンバーは、その中の全アルバムを閲覧できます。共有リンクに付く**カバーのサムネイルは、リンクを知っていればログイン前でも閲覧できます**。[共有の仕組み](docs/library.md#share-a-link-or-send-files)

## アーカイブしたあとも、写真を見返せる

写真や動画に変更がないアルバムを、たとえば180日後に[自動でアーカイブ](docs/library.md#auto-archive)できます。期間と保存クラスはアルバムごとに変更でき、どのクラスでも写真のプレビューとサムネイルはすぐに見られます。
**Instant Retrieval** なら、取り出し料金はかかりますが、動画の再生や原本のダウンロードもすぐにできます。
**Flexible Retrieval** と **Deep Archive** では、アルバムを復元するまで動画は静止画で表示されます。

![アーカイブ済みのキャンプのアルバムに並ぶ写真、動画の静止画、設定ボタン](docs/images/archive.jpg)

## 保存料の目安

東京リージョンの **S3 月額保存料**を原本の合計容量別に比較しました。S3 Standard は原本をすべて通常保存し、Glacier の各行は原本の 90% をアーカイブします。全行とも原本の 5% 相当のプレビューとサムネイルを S3 Standard に保存します。

| 保存クラス | 100 GB | 500 GB | 1,000 GB |
| --- | ---: | ---: | ---: |
| S3 Standard | $2.63 | $13.13 | $26.25 |
| Glacier Instant Retrieval | $0.83 | $4.13 | $8.25 |
| **Glacier Flexible Retrieval** | **$0.78** | **$3.90** | **$7.80** |
| Glacier Deep Archive | $0.56 | $2.78 | $5.55 |

[手動アーカイブ](docs/library.md#archive-restore-and-delete)の初期値は **Flexible Retrieval** です。自動アーカイブは初期状態ではオフで、有効にすると **Instant Retrieval** が初期選択されます。
最低保存期間は Instant Retrieval と Flexible Retrieval が90日、Deep Archive が180日です。
取り出し、転送、リクエストなどの費用は含みません。[計算方法と AWS の料金表](docs/operations.md#storage-examples)

## アーキテクチャ

Terraform で Go 製の Lambda 関数を ARM64 環境に2つデプロイします。
Web 側がアクセス権を確認して有効期間の短い署名付き URL を発行し、ブラウザは S3 と直接ファイルをやり取りします。
プレビュー生成、アーカイブ、復元はワーカーが担当します。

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

[詳細な構成図とジョブの流れ](docs/serverless.md)

## はじめ方

1. [AWS アカウント](deploy/iam/README.md)と [Google OAuth クライアント](docs/serverless.md#login-secret)を準備します。
2. AWS CLI v2、Bash、ARM64 対応の Docker Buildx を用意し、[Terraform でデプロイ](docs/terraform.md)します。
3. 家族を招待する前に、テスト用の写真や動画で[動作を確認](docs/operations.md#before-opening-the-library)します。[1ファイルのアップロード上限](docs/terraform.md#upload-limit)は初期値が 100 MiB で、最大 4 GiB まで設定できます。

**原本のバックアップは別途保管してください。** AWS Backup の対象は DynamoDB のメタデータです。アーカイブは原本の保存クラスを変更するため、コピーは増えません。
初期設定の月額 5 米ドルの予算は AWS アカウント全体の通知用で、支出を制限する機能はありません。

[運用と復旧](docs/operations.md) · [開発への参加](CONTRIBUTING.md) · [写真の出典](docs/images/README.md)

リンク先のガイドは英語です。

## ライセンス

kinframe のコードとドキュメントは [MIT License](LICENSE) で公開しています。
外部ライブラリや[スクリーンショット内の写真](docs/images/README.md)には、それぞれのライセンスが適用されます。
