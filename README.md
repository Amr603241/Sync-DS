<div align="center">

<a href="https://github.com/Amr603241/Sync-DS">
  <img src="docs/images/sync-ds-logo-horizontal.svg" alt="Sync DS — فضاء البيانات (Data Space)" width="420" />
</a>

<h3>منصة المزامنة الخاصة من نظير إلى نظير — هوية عربية متكاملة، أمان مشفر، وإدارة احترافية</h3>
<p><strong>Sync DS (Data Space)</strong> — Private Peer-to-Peer File Synchronization Engine Built on Syncthing</p>

<p>
  <a href="https://github.com/Amr603241/Sync-DS/releases">
    <img src="https://img.shields.io/github/v/release/Amr603241/Sync-DS?include_prereleases&style=for-the-badge&color=1D4ED8&label=Latest%20Release" alt="Latest Release" />
  </a>
  <a href="https://github.com/Amr603241/Sync-DS/actions/workflows/release.yml">
    <img src="https://img.shields.io/github/actions/workflow/status/Amr603241/Sync-DS/release.yml?style=for-the-badge&label=Build%20Status" alt="Build Status" />
  </a>
  <a href="LICENSE">
    <img src="https://img.shields.io/badge/License-MPL--2.0-0891B2?style=for-the-badge" alt="License: MPL-2.0" />
  </a>
  <a href="go.mod">
    <img src="https://img.shields.io/badge/Go-1.27-00ADD8?style=for-the-badge&logo=go&logoColor=white" alt="Go 1.27" />
  </a>
  <img src="https://img.shields.io/badge/Platform-Windows%20%7C%20Linux%20%7C%20macOS-0F172A?style=for-the-badge" alt="Platform: Windows / Linux / macOS" />
</p>

<p>
  <a href="#نظرة-عامة">نظرة عامة</a> &bull;
  <a href="#معرض-الواجهة">معرض الواجهة</a> &bull;
  <a href="#المميزات-الرئيسية">المميزات الرئيسية</a> &bull;
  <a href="#دليل-التثبيت-والتشغيل-السريع">التثبيت والتشغيل</a> &bull;
  <a href="#english-overview">English</a> &bull;
  <a href="#المطور-والترخيص">المطوّر والترخيص</a>
</p>

</div>

---

## نظرة عامة

**Sync DS — فضاء البيانات (Data Space)** هو نظام مزامنة ملفات مستمر وخاص بين أجهزتك مباشرةً (**Peer-to-Peer**) دون الحاجة لوسيط سحابي مركزي، مع تشفير كامل لحركة النقل والتحقق من هوية الأجهزة عبر شهادات TLS.

تم تطوير هذه النسخة لتقديم تجربة استخدام عربية احترافية من الدرجة الأولى مع واجهة قياس فورية، ونسخ احتياطي مشفّر للهوية والإعدادات، وأدوات تشخيص وأمان وتشغيل دائم مدمجة لبيئة Windows ومنصات سطح المكتب والخوادم.

---

## معرض الواجهة

<table>
  <tr>
    <td width="50%" align="center">
      <strong>الواجهة العربية RTL — الثيم الداكن وشريط الملخص الفوري</strong><br />
      <img src="docs/images/dashboard-ar-dark.png" alt="Sync DS Arabic RTL Dark Dashboard with Telemetry Strip" />
    </td>
    <td width="50%" align="center">
      <strong>الثيم الفاتح — واجهة نظيفة ومتعددة اللغات</strong><br />
      <img src="docs/images/dashboard-light.png" alt="Sync DS Light Theme Dashboard" />
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <strong>رمز الدعوة السريع بضغطة واحدة (<code>STINV1</code>) ورمز QR</strong><br />
      <img src="docs/images/quick-pairing-invite.png" alt="Quick Pairing Invite Token and Device QR Code" />
    </td>
    <td width="50%" align="center">
      <strong>النسخ الاحتياطي المشفر واللقطات التلقائية والجدولة</strong><br />
      <img src="docs/images/backup-analytics.png" alt="Encrypted Backup, Local Snapshots, and Scheduled Backup" />
    </td>
  </tr>
</table>

---

## المميزات الرئيسية

### 1. واجهة مساحة العمل الحديثة بـ 4 ثيمات ودعم عربي كامل (`v4.1 Workspace App Shell`)
- **هيكل مساحة عمل متكامل (`App Shell`):** شريط علوي موحّد مع زر الإنشاء السريع **`+ إضافة جديد` (`Quick Create`)**، وشريط جانبي ذكي قابل للطي (`Overview` / `Folders` / `Devices` / `Security & Tools`) وشريط سفلي للجوال من 5 تبويبات.
- **أربعة ثيمات مدمجة (`Design Tokens 2.0`):** التبديل الفوري بين `Auto` و`Light` و`Dark` و`Black OLED` مع حدود نظيفة ودعم RTL أصيل.
- **تعريب شامل واتجاه `RTL`:** دعم كامل للغة العربية عبر **`1013` مفتاح ترجمة** متزامنة في [lang-ar.json](gui/default/assets/lang/lang-ar.json) و[lang-en.json](gui/default/assets/lang/lang-en.json)، مع عزل اتجاه المعرّفات والمسارات والأرقام التقنية (`Bidi Isolation`).
- **البحث والأوامر السريعة (`Ctrl+K`) ولوحة الأسطول الحي:** نافذة بحث فورية للوصول للمجلدات والأجهزة والتعارضات والأدوات بلوحة المفاتيح، مع بطاقات حديثة للمجلدات (مع زر **فتح المجلد المحلي الآمن**) والأجهزة، ومبدّل كثافة اللوحة (`Compact` / `Standard` / `Operations Fleet`).
- **معالجات إضافة فائقة البساطة (`Zero-Friction Wizards`):** ربط جهاز جديد في ثوانٍ عبر الأجهزة القريبة أو `STINV1` و`QR Code` جنباً إلى جنب، وإنشاء مجلد مزامنة من خطوة واحدة (الاسم والمسار والقالب والأجهزة المشاركة وقوالب التجاهل الذكية في شاشة واحدة مع طي الإعدادات المتقدمة).

### 2. الاقتران السريع وإدارة أسطول الأجهزة
- **رمز الدعوة السريع (`STINV1-...`):** توليد ونسخ رمز دعوة موقّع يتضمن هوية الجهاز والاسم والعناوين للربط الفوري في نافذة إضافة الجهاز دون إدخال يدوي معقّد.
- **اكتشاف فوري محسّن:** بطاقات تفاعلية للأجهزة المكتشفة تعرض نوع الاتصال (`LAN` / `WAN` / `Relay`) وآخر ظهور، مع تنظيف تلقائي وفحص فوري للمعرّف عند اللصق.
- **مشاركة أسطول الأجهزة (`Roster`):** تصدير واستيراد قائمة الأجهزة الموثوقة بصيغة `.syncds-devices.json` لإعادة تهيئة الأجهزة المتعددة بسرعة.

### 3. النسخ الاحتياطي المشفر والجدولة الذكية
- **حزمة استعادة كاملة (`.stbackup`):** تصدير واستعادة الإعدادات ومفاتيح الهوية (`config.xml`، `cert.pem`، `key.pem`، مع خيار شهادات HTTPS) وبصمات SHA-256 في `manifest.json`.
- **تشفير قياسي قوي:** حماية اختيارية بكلمة مرور عبر `PBKDF2-SHA256` + `AES-256-GCM`، مع حماية من ثغرات `Zip-Slip` والكتابة الذرية وأخذ لقطة أمان تلقائية قبل أي استعادة.
- **لقطات وجدولة تلقائية:** حفظ لقطات محلية تلقائية عند تغيير الإعدادات في مجلد `backups/`، وجدولة دورية تلقائية إلى أي مجلد محلي أو متزامن مع حجب كلمة المرور عن حزم الدعم الفني.

### 4. الأمان، صلاحيات RBAC، والتدقيق وإحصائيات المزامنة
- **قفل الواجهة السريع وصلاحيات المشاهد (`Admin / Viewer PIN RBAC`):** حماية اللوحة برمز مسؤول رقمي مشفّر بـ `bcrypt` مع عدّاد خمول، ورمز مشاهد اختياري للقراءة فقط يمنع التعديلات (`403 Forbidden`) ويوثّق أي محاولة مرفوضة تلقائياً.
- **سجل التدقيق المقاوم للتلاعب (`SHA-256 Audit Trail`):** توثيق العمليات الحساسة في `audit-syncds.jsonl` بتسلسل تجزئة مترابط مع حجب تلقائي للأسرار وإمكانية التحقق والتصدير.
- **معالج التشفير من طرف إلى طرف (`E2EE Wizard`):** توليد وتطبيق كلمات مرور تشفير قوية للأجهزة غير الموثوقة مع مؤشر قوة المفتاح وتحذير الحفظ الآمن.
- **مدير التعارضات (`Conflict Manager`):** فحص جميع المجلدات بحثاً عن ملفات `.sync-conflict-*` ومقارنتها مع الملف الأصلي (الحجم وتاريخ التعديل) لحذف المتعارض أو اعتماده بضغطة واحدة.
- **إحصائيات المزامنة (`Sync Analytics`):** تتبّع حجم التنزيل والرفع والملفات المتزامنة يومياً لمدة `30` يوماً مع مخطط بياني `SVG` مدمج وترتيب أكثر المجلدات نشاطاً.
- **التنبيهات التشغيلية عن بُعد (`Telegram` / `Webhook HMAC-SHA256` / `SMTP Email`):** موزّع تنبيهات متعدد القنوات مع منع تكرار الإشعارات (`Cooldown`) وزر اختبار فوري من الإعدادات.

### 5. خدمة Windows دائمة، أيقونة شريط المهام، وميزات الشركات
- **خدمة خلفية أصلية موثوقة (`SyncDS`):** تثبيت وإدارة وإصلاح Sync DS كخدمة Windows عبر `--service-home=<path|portable|shared>` مع ضبط أذونات NTFS لحساب `LocalSystem` تلقائياً، ورفع صلاحيات UAC تفاعلي يلتقط رمز الخروج ورسالة الخطأ الحقيقية، وتشخيص أسباب التوقف من `Event Log` مع زر **"إصلاح وتشغيل الخدمة بنقرة واحدة"**.
- **أيقونة شريط المهام الأصلية (`sync-ds tray`):** أيقونة Windows خفيفة بدون اعتماديات خارجية (`Pure Go / Win32 API`) بأربع حالات حية، قائمة سريعة عربية/إنجليزية (فتح اللوحة، إدارة الخدمة، `Pause/Resume All`، نسخ `STINV1` للحافظة، وفحص التحديثات)، وإشعارات سطح المكتب الأصلية.
- **حزمة النشر السريع للأجهزة الجديدة (`sync-ds deploy-kit generate`):** تصدير سكربت `SyncDS-Deploy.ps1` ذاتي التشغيل لتهيئة الأجهزة الجديدة وضبط الجدار الناري والخدمة والأيقونة والاقتران التلقائي بضغطة واحدة.
- **جدولة حدود السرعة الأسبوعية (`QoS Schedules`):** قواعد زمنية حسب الأيام والساعات (بما فيها القواعد العابرة لمنتصف الليل) مع خيار تجاوز مؤقت لمدة ساعة (`Snooze 1h`).
- **كاشف تعارض المنافذ ومراقب القرص الذكي:** تحديد العملية أو نطاق `Hyper-V` الذي يحجز المنافذ (`8384` / `22000`) مع انتقال فوري لمنفذ آمن، ومراقبة مساحة القرص وحجم `.stversions` مع تنظيف انتقائي آمن للنسخ القديمة.
- **فحص البيئة الذكي (`sync-ds doctor`) والتحديث الموقّع:** أداة تشخيص قرائية شاملة وتحديث مباشر موقّع بـ ECDSA من [Amr603241/Sync-DS Releases](https://github.com/Amr603241/Sync-DS/releases) مع آلية رجوع تلقائي عبر الويب عند تقييد GitHub API.

---

## دليل التثبيت والتشغيل السريع

### 1. برنامج التثبيت المستقل بنقرة واحدة (Windows — الموصى به في v4.0)
1. نزّل `sync-ds-setup-windows-amd64-v4.0.0-ds.1.exe` من صفحة [Releases](https://github.com/Amr603241/Sync-DS/releases) وشغّله مباشرة.
2. يقوم المثبّت المدمج (بدون أي اعتماديات خارجية) بفك التثبيت في `C:\Program Files\SyncDS`، ضبط أذونات المجلد المشترك `C:\ProgramData\SyncDS`، إزالة أي قواعد حظر متعارضة وفتح الجدار الناري، تثبيت وتشغيل خدمة `SyncDS`، تفعيل أيقونة شريط المهام لجميع الجلسات (`HKLM`)، وإضافة اختصارات قائمة ابدأ وإزالة التثبيت في Windows.
3. لدعم التثبيت الصامت في الشبكات والمؤسسات:
   ```powershell
   .\sync-ds-setup-windows-amd64-v4.0.0-ds.1.exe /VERYSILENT /DATAMODE=shared
   ```

### 2. التنزيل والتشغيل المحمول المباشر (Windows / Linux / macOS)
1. أو نزّل الأرشيف المحمول من صفحة [Releases](https://github.com/Amr603241/Sync-DS/releases) وفك ضغط الملف التنفيذي `sync-ds.exe` في المجلد المطلوب (مثل `C:\SyncDS`).
2. للتشغيل التفاعلي المباشر:
   ```powershell
   .\sync-ds.exe
   ```
   ثم افتح المتصفح على العنوان الافتراضي: `http://127.0.0.1:8384`

### 2. التثبيت والتشغيل كخدمة Windows دائمة (`SyncDS`)
شغّل الطرفية بصلاحيات المسؤول (**Run as Administrator**) ونفّذ:

```powershell
# تثبيت الخدمة وتشغيلها مباشرة مع تثبيت مجلد الإعدادات
.\sync-ds.exe service install --service-home="C:\SyncDS\Data" --start

# فحص حالة الخدمة
.\sync-ds.exe service status

# إيقاف الخدمة أو إزالتها عند الحاجة
.\sync-ds.exe service stop
.\sync-ds.exe service uninstall
```

> [!TIP]
> إذا وُجد ملف `config.xml` بجانب `sync-ds.exe` دون تمرير `--service-home` أو `--home`، تلتقط الخدمة مسار المجلد المحمول تلقائياً عند التثبيت.

### 3. أوامر التشخيص والنسخ الاحتياطي (`CLI`)

```powershell
# فحص شامل للهوية والمنافذ وجدار الحماية والخدمة ومساحة القرص
.\sync-ds.exe doctor
.\sync-ds.exe doctor --json

# تصدير نسخة احتياطية مشفرة كاملة
.\sync-ds.exe backup export --out="D:\Backups\syncds-identity.stbackup" --passphrase="StrongPassword"

# التحقق من سلامة النسخة واستعراض محتواها دون تعديل
.\sync-ds.exe backup restore --in="D:\Backups\syncds-identity.stbackup" --passphrase="StrongPassword" --dry-run

# استعادة النسخة مع أخذ لقطة أمان مسبقة تلقائياً
.\sync-ds.exe backup restore --in="D:\Backups\syncds-identity.stbackup" --passphrase="StrongPassword"

# فحص وإصلاح خدمة Windows وتشغيلها كمسؤول
.\sync-ds.exe service repair --service-home="shared" --start

# تشغيل أيقونة شريط المهام في جلسة المستخدم
.\sync-ds.exe tray

# توليد سكربت نشر جاهز للأجهزة الجديدة
.\sync-ds.exe deploy-kit generate --out="SyncDS-Deploy.ps1" --service-home="shared"

# استعراض اللقطات التلقائية المحلية
.\sync-ds.exe backup list
```

### 4. البناء من المصدر

يتطلب [Go 1.27+](https://go.dev/dl/) و[Node.js](https://nodejs.org/) (للتحقق من ملفات الواجهة):

```powershell
# تضمين ملفات الواجهة الرسومية والترجمات المحدّثة
go run build.go assets

# بناء الملف التنفيذي Sync DS
go run build.go build sync-ds
```

---

## English Overview

**Sync DS (Data Space)** is a privacy-first, continuous peer-to-peer file synchronization platform powered by the Syncthing engine and re-engineered with a cohesive multi-theme UI, full Arabic RTL localization, encrypted identity portability, and Windows service management.

### Key Capabilities

| Area | Highlights |
| :--- | :--- |
| **UI & Bilingual RTL** | Modern `App Shell` (Collapsible Sidebar + `+ Quick Create` + 5-tab Mobile Dock), 4 themes (`Auto`, `Light`, `Dark`, `Black OLED`), `Ctrl+K` Command Palette, 1-Step Folder & Zero-Friction Device Wizards (Nearby LAN + side-by-side `STINV1`/`QR`), Local Folder Open, and `1013` synchronized `EN`/`AR` keys. |
| **Quick Pairing & Fleet** | One-click `STINV1-...` invite tokens, One-Click Multi-PC `SyncDS-Deploy.ps1` kit, live Fleet topology endpoint (`/rest/syncds/fleet/summary`), rich device discovery cards (`LAN`/`WAN`/`Relay`), and `.syncds-devices.json` roster import/export. |
| **Encrypted Backups** | Password-protected `.stbackup` bundles (`PBKDF2-SHA256` + `AES-256-GCM`), Zip-Slip protection, automatic local snapshots, and scheduled directory backups. |
| **Security, RBAC & Alerts** | Admin + Read-Only Viewer PIN RBAC (`403 Forbidden`), SHA-256 hash-chained `audit-syncds.jsonl` log, Zero-Trust E2EE key wizard, Conflict Manager, 30-day SVG Analytics, Smart Disk Guard Pruner, Weekly QoS Schedules, Port Conflict Detector, and Telegram / HMAC Webhook / SMTP Alerts. |
| **Windows Installer & CLI** | Pure-Go standalone `sync-ds-setup.exe` (`/SILENT`, `/VERYSILENT`, `/UNINSTALL`), persistent `SyncDS` Windows Service (ACL + Firewall `Block` rule cleanup + HKLM Tray), `sync-ds tray`, `sync-ds doctor`, and ECDSA-signed self-updates. |

### Quick Commands

```powershell
# Run read-only system health diagnostics
.\sync-ds.exe doctor

# Install & start the Windows Service
.\sync-ds.exe service install --service-home="C:\SyncDS\Data" --start

# Build GUI assets and executable from source
go run build.go assets
go run build.go build sync-ds
```

---

## المطوّر والترخيص

- **المطوّر:** عمرو الميدان (**Amr Al-Maidan — فضاء البيانات / Data Space**)
- **مستودع GitHub الرسمي:** [github.com/Amr603241/Sync-DS](https://github.com/Amr603241/Sync-DS)
- **الإبلاغ عن المشكلات والمقترحات:** [GitHub Issues](https://github.com/Amr603241/Sync-DS/issues)
- **الترخيص:** هذا المشروع مفتوح المصدر بموجب ترخيص [Mozilla Public License 2.0 (MPL-2.0)](LICENSE)، ويعتمد في نواته على محرك المزامنة مفتوح المصدر [Syncthing](https://github.com/syncthing/syncthing).
