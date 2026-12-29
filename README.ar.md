<div dir="rtl">

# KobriSH

<p align="center">
  <img src="docs/logo.png" alt="KobriSH" width="160">
</p>

<p align="center">
  <a href="README.md">English</a> ·
  <b>العربية</b>
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Linux%20%7C%20Windows%20%7C%20macOS-16998A" alt="لينكس وويندوز وماك">
  <img src="https://img.shields.io/badge/License-Apache%202.0-blue" alt="ترخيص Apache 2.0">
</p>

**خوادمك كأنها مجلدات على حاسوبك.** يتصل KobriSH بخوادمك عبر SSH، ويضع ملفاتها والطرفية وحالتها في نافذة
واحدة.

<p align="center">
  <img src="docs/screenshots/desktop-ar.png" width="820" alt="ملفات الخادم والطرفية في نافذة واحدة">
</p>

## ماذا يمكنك أن تفعل

- 📁 **الملفات**: تصفّح الخادم كأنه مجلد، وبجانبه ملفات حاسوبك. انسخ وقص والصق، حتى بين خادمين، واسحب الملفات لرفعها أو تنزيلها
  (والنقل الذي انقطع يُكمل من حيث توقف)، وأعد التسمية واحذف وعدّل.
- 💻 **الطرفية**: طرفيات في تبويبات، بجانب الملفات أو بملء المساحة. وقسّم التبويب لترى عدة طرفيات معًا.
- 🗂️ **عدة خوادم معًا**: لكل خادم مفتوح تبويب، والبحث يصل بك إلى أي منها. ورتّبها في تصنيفات، وأضفها من ملف CSV،
  وارفع ملفات أو نفّذ أمرًا على كثير منها معًا.
- 📊 **حالة الخادم**: القرص والذاكرة والمعالج وزمن الاستجابة في لمحة. والاتصال الذي ينقطع يعود وحده،
  وتبقى ملفاتك وطرفياتك في مكانها.
- ⚙️ **الخدمات**: ما يعمل وما تعطّل على خادم لينكس، مع التشغيل والإيقاف وإعادة التشغيل والسجل.
- 🔀 **الأنفاق**: الوصول إلى قاعدة بيانات أو موقع لا يراه إلا الخادم (توجيه محلي وبعيد وSOCKS).
- 🔄 **المزامنة**: الخوادم والمفاتيح والإعدادات نفسها على حواسيبك وهاتفك، عبر خادم من خوادمك أو مباشرة عبر Wi-Fi.
- 🔒 **الأمان**: كلمات المرور والمفاتيح في خزنة مشفّرة بكلمة مرور رئيسية واحدة. والمزامنة، واتصالات SSH مع
  الخوادم التي تدعمه، بتشفير مقاوم للحوسبة الكمّية.

## البداية

1. [نزّل](#التنزيل) KobriSH وثبّته.
2. اختر كلمة مرور رئيسية. هي تحمي كل ما تحفظه، ولا يمكن استعادتها.
3. اضغط **إضافة خوادم**، واكتب العنوان والمستخدم وكلمة المرور أو المفتاح، ثم **حفظ واتصال**.

يشرح [دليل الاستخدام](docs/user-guide.ar.md) كل شاشة بالصور، وفيه اختصارات لوحة المفاتيح.

## التنزيل

**الإصدار <bdi>1.0.0 Beta-6</bdi>** (64 بت). وبقية الإصدارات في [صفحة الإصدارات](https://github.com/kobri-sh/kobrish/releases).

| النظام | التنزيل | التثبيت |
|---|---|---|
| ويندوز 10 أو أحدث | <a dir="ltr" href="https://github.com/kobri-sh/kobrish/releases/download/v1.0.0-beta-6/kobrish-v1.0.0-beta-6-windows-setup.exe">kobrish-v1.0.0-beta-6-windows-setup.exe</a> | شغّله (لا يحتاج إلى صلاحيات المسؤول) |
| أوبونتو / ديبيان | <a dir="ltr" href="https://github.com/kobri-sh/kobrish/releases/download/v1.0.0-beta-6/kobrish_1.0.0-beta-6_amd64.deb">kobrish_1.0.0-beta-6_amd64.deb</a> | <code dir="ltr">sudo apt install ./&lt;file&gt;.deb</code> |
| فيدورا / أوبن سوزي | <a dir="ltr" href="https://github.com/kobri-sh/kobrish/releases/download/v1.0.0-beta-6/kobrish-1.0.0-beta-6.x86_64.rpm">kobrish-1.0.0-beta-6.x86_64.rpm</a> | <code dir="ltr">sudo dnf install ./&lt;file&gt;.rpm</code> |
| توزيعات لينكس الأخرى | <a dir="ltr" href="https://github.com/kobri-sh/kobrish/releases/download/v1.0.0-beta-6/kobrish-v1.0.0-beta-6-linux-amd64.tar.gz">kobrish-v1.0.0-beta-6-linux-amd64.tar.gz</a> | فك الضغط ثم شغّل <code dir="ltr">./install.sh</code> (أو <code dir="ltr">./kobrish</code> مباشرة) |
| ماك | <a dir="ltr" href="https://github.com/kobri-sh/kobrish/releases/download/v1.0.0-beta-6/kobrish-v1.0.0-beta-6-macos.dmg">kobrish-v1.0.0-beta-6-macos.dmg</a> | افتحه واسحب التطبيق إلى مجلد التطبيقات |

قد يحذّرك ويندوز أو ماك عند أول تشغيل، لأن النسخة التجريبية غير موقّعة بعد. في ويندوز اختر **More info** ثم
**Run anyway**، وفي ماك اسمح به من **System Settings > Privacy & Security**.

يُعلمك التطبيق عند صدور إصدار جديد. ثبّته فوق القديم، وستبقى خوادمك وإعداداتك كما هي.

**تستخدم الهاتف؟** KobriSH لأندرويد قادم قريبًا على Google Play.

## البناء من المصدر

تحتاج إلى Go 1.27 أو أحدث.

<div dir="ltr">

```sh
go run ./cmd/kobrish                # تشغيل التطبيق
go test ./...                       # تشغيل الاختبارات
scripts/build.sh linux windows      # بناء الحزم في مجلد build/
```

</div>

## الترخيص

KobriSH مرخّص بترخيص <a href="LICENSE" dir="ltr">Apache License 2.0</a>.

وهو مبني على <a href="https://gioui.org" dir="ltr">Gio</a> و<a href="https://pkg.go.dev/golang.org/x/crypto" dir="ltr">golang.org/x/crypto</a>
و<a href="https://github.com/pkg/sftp" dir="ltr">pkg/sftp</a> و<a href="https://charm.land/cvt" dir="ltr">Charm cvt</a> وخطوط Noto
ومشاريع مفتوحة المصدر أخرى. وتراخيصها في <a href="THIRD-PARTY-LICENSES.txt" dir="ltr">THIRD-PARTY-LICENSES.txt</a>،
ويأتي هذا الملف مع كل تنزيل.

</div>
