<div align="center">

<a href="https://github.com/Amr603241/Sync-DS">
  <img src="docs/images/sync-ds-logo-horizontal.svg" alt="Sync DS — فضاء البيانات (Data Space)" width="440" />
</a>

<h3>منصة المزامنة الخاصة من نظير إلى نظير — واجهة مساحة عمل عصرية، عربية RTL أصيلة، وأمان مؤسسي مشفر</h3>
<p><strong>Sync DS (Data Space)</strong> — Private Peer-to-Peer File Synchronization Platform Powered by Syncthing</p>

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
  <a href="#معرض-الواجهة-الحية">معرض الواجهة</a> &bull;
  <a href="#المميزات-الرئيسية">المميزات الرئيسية</a> &bull;
  <a href="#التنزيل-والتثبيت-السريع">التنزيل والتثبيت</a> &bull;
  <a href="#english-overview">English Overview</a> &bull;
  <a href="#المطوّر-والترخيص">الترخيص</a>
</p>

<br />

<img src="docs/images/dashboard-overview-light.png" alt="Sync DS v4.1 Workspace Overview — Light Theme" width="100%" />

</div>

---

## نظرة عامة

**Sync DS — فضاء البيانات (Data Space)** هو محرك مزامنة ملفات مستمر وخاص بين أجهزتك مباشرةً (**Peer-to-Peer**) عبر بروتوكول TLS مشفر دون وسيط سحابي مركزي أو حدود تخزين مفروضة.

يركّز إصدار **v4.1** على **مساحة عمل حديثة نظيفة (`Workspace App Shell`)**: شريط جانبي ذكي قابل للطي، بحث وأوامر فورية عبر `Ctrl+K`، معالجات إضافة فائقة البساطة (`Quick Pairing` و`1-Step Add Folder`)، تعريب `RTL` متكامل، وأدوات أمان وموثوقية لنظام Windows والخوادم.

---

## معرض الواجهة الحية

<table>
  <tr>
    <td width="50%" align="center" valign="top">
      <strong>الوضع الداكن ولوحة عمليات الأسطول الحي (<code>Operations Fleet</code>)</strong><br />
      <img src="docs/images/dashboard-overview-dark.png" alt="Sync DS Dark Theme with Operations Fleet Telemetry" />
    </td>
    <td width="50%" align="center" valign="top">
      <strong>الواجهة العربية الكاملة (<code>RTL</code>) وإدارة المجلدات</strong><br />
      <img src="docs/images/dashboard-arabic-rtl.png" alt="Sync DS Full Arabic RTL Workspace and Folders View" />
    </td>
  </tr>
  <tr>
    <td width="50%" align="center" valign="top">
      <strong>معالج الاقتران الفوري (<code>STINV1</code> + <code>QR Code</code>)</strong><br />
      <img src="docs/images/quick-add-wizard.png" alt="Zero-Friction Add Device Wizard with STINV1 Invite and QR Code" />
    </td>
    <td width="50%" align="center" valign="top">
      <strong>تصميم الجوال المتجاوب وشريط الـ 5 تبويبات السفلي (<code>390&times;844</code>)</strong><br />
      <img src="docs/images/mobile-responsive.png" alt="Sync DS Responsive Mobile View with 5-Tab Bottom Navigation Dock" width="260" />
    </td>
  </tr>
</table>

---

## المميزات الرئيسية

### 1. واجهة مساحة العمل الحديثة (`Workspace App Shell v4.1`)
- **هيكل منظم بدون تشتيت:** شريط علوي موحّد يتضمن زر الإنشاء السريع **`+ إضافة جديد` (`Quick Create`)** والبحث الشامل **`Ctrl+K`** ومؤشرات الخدمة والثيم واللغة والقفل، مع شريط جانبي قابل للطي (**نظرة عامة**، **المجلدات**، **الأجهزة**، **الأدوات والأمان**).
- **أربعة ثيمات متكاملة (`Design Tokens 2.0`):** `Auto` (يتبع النظام)، و`Light`، و`Dark`، و`Black OLED`، مع أرقام مجدولة (`tabular-nums`) واحترام إعداد `prefers-reduced-motion`.
- **تعريب عربي `RTL` أصيل:** واجهة عربية متكاملة متزامنة في [lang-ar.json](gui/default/assets/lang/lang-ar.json) و[lang-en.json](gui/default/assets/lang/lang-en.json) مع عزل اتجاه المعرّفات ومسارات الملفات (`Bidi Isolation`).
- **تجربة جوال كاملة:** تتحول اللوحة تلقائياً تحت عرض `768px` إلى بطاقات بعمود واحد مع شريط تنقل سفلي من 5 تبويبات (`Overview` / `Folders` / `Devices` / `Search` / `Menu`) ودرج سحب متوافق مع RTL/LTR.
- **مبدّل كثافة اللوحة ولوحة الأسطول:** التبديل السريع بين `Compact` و`Standard` و`Operations Fleet` لعرض بطاقات الأسطول الحي (`LAN` / `WAN` / `Relay`) ونسب الإنجاز والتعارضات عبر `/rest/syncds/fleet/summary`.

### 2. معالجات إضافة فائقة البساطة (`Zero-Friction Wizards`)
- **إضافة جهاز في ثوانٍ:** استيراد ملف تعريف أو لصق رمز الدعوة **`STINV1-...`** للاقتران بنقرة واحدة، مع عرض رمز `QR` ورمز دعوة جهازك جنباً إلى جنب، ومشاركة المجلدات فوراً من نفس الشاشة مع طي الخيارات المتقدمة.
- **إضافة مجلد بخطوة واحدة (`1-Step Add Folder`):** الاسم والمسار وقالب العمل (`أوراق عمل` / `نسخ احتياطي` / `مشاركة عامة`)، وقوالب أنماط التجاهل الجاهزة (`.stignore`)، والأجهزة المشاركة في شاشة واحدة نظيفة.
- **زر فتح المجلد المحلي الآمن:** فتح مجلد المزامنة مباشرةً في مستكشف الملفات المحلي على سطح المكتب مع نسخ المسار تلقائياً كبديل عند الوصول من جهاز بعيد.

### 3. الأمان المؤسسي، النسخ الاحتياطي، والتدقيق
- **قفل اللوحة وصلاحيات `Admin / Viewer RBAC`:** قفل رقمي مشفر بـ `bcrypt` مع عدّاد خمول، وصلاحية **مشاهد للقراءة فقط (`Viewer`)** تمنع تعديل الإعدادات أو المجلدات (`403 Forbidden`) وتسجّل أي محاولة مرفوضة.
- **سجل تدقيق مقاوم للتلاعب (`audit-syncds.jsonl`):** تسلسل تجزئة مترابط `SHA-256 Hash Chain` يوثّق العمليات الحساسة مع حجب الأسرار وإمكانية التحقق والتصدير.
- **معالج التشفير من طرف إلى طرف (`E2EE`):** توليد وتطبيق كلمات مرور تشفير قوية للأجهزة غير الموثوقة مع مؤشر قوة المفتاح.
- **النسخ الاحتياطي المشفر (`.stbackup`):** تصدير واستعادة الإعدادات ومفاتيح الهوية (`PBKDF2-SHA256` + `AES-256-GCM`) مع فحص سلامة SHA-256، لقطات أمان تلقائية قبل الاستعادة، وجدولة نسخ دوري.
- **مدير التعارضات، إحصائيات 30 يوماً، والتنبيهات:** معالجة ملفات `.sync-conflict-*` بمقارنة الحجم والتاريخ، رسوم بيانية `SVG` لحجم المزامنة، وتنبيهات فورية عبر **Telegram** و**Webhook HMAC-SHA256** و**SMTP Email**.

### 4. نظام Windows: المثبّت، الخدمة، أيقونة شريط المهام، والترقيات
- **مثبّت Windows مستقل (`sync-ds-setup.exe`):** ملف تنفيذي واحد بدون اعتماديات خارجية يفك التثبيت إلى `C:\Program Files\SyncDS`، يضبط أذونات `LocalSystem`، يزيل قواعد `Block` المتعارضة ويفتح منافذ الجدار الناري (`22000` / `21027` / `8384`)، ويثبّت الخدمة وأيقونة شريط المهام (`HKLM` عبر الجلسات)، مع دعم `/SILENT` و`/VERYSILENT` و`/UNINSTALL`.
- **خدمة خلفية دائمة (`SyncDS`) وأيقونة أصلية (`sync-ds tray`):** إدارة وتشخيص أسباب التوقف من `Event Log`، أيقونة شريط مهام خفيفة بـ Win32 API لإدارة الخدمة والمزامنة ونسخ `STINV1` وفحص التحديثات.
- **حزمة نشر الأسطول (`SyncDS-Deploy.ps1`) و`sync-ds doctor`:** توليد سكربت تهيئة ونشر جماعي للأجهزة الجديدة، وفحص شامل للمنافذ (`Hyper-V` / العمليات المتعارضة) والقرص والجدار الناري.
- **ترقية ذاتية موقّعة بـ ECDSA بدون تعارض أقفال Windows:** تنزيل وتحديث مباشر مع تجاوز تلقائي لملفات `.old` المقفولة من عمليات شريط المهام السابقة وتنظيفها عند الإقلاع.

---

## التنزيل والتثبيت السريع

### 1. حزم التنزيل الرسمية ([صفحة الإصدارات Releases](https://github.com/Amr603241/Sync-DS/releases))

| المنصة | الملف | الوصف |
| :--- | :--- | :--- |
| **Windows (x64) — الموصى به** | `sync-ds-setup-windows-amd64-v4.1.1-ds.1.exe` | مثبّت مستقل بنقرة واحدة (الخدمة + الجدار الناري + أيقونة النظام + اختصارات التثبيت/الإزالة) |
| **Windows (x64) محمول** | `sync-ds-windows-amd64-v4.1.1-ds.1.zip` | نسخة محمولة مباشرة (`sync-ds.exe`) بدون تثبيت |
| **Windows (ARM64) محمول** | `sync-ds-windows-arm64-v4.1.1-ds.1.zip` | لأجهزة Windows ARM64 |
| **Linux (amd64 / arm64)** | `sync-ds-linux-*-v4.1.1-ds.1.tar.gz` | حزمة تشغيل مباشرة لخوادم وسطح مكتب Linux |
| **macOS (Universal / Apple Silicon)** | `sync-ds-macos-*-v4.1.1-ds.1.zip` | حزمة تشغيل لنظام macOS |

### 2. التثبيت الصامت للمثبّت (Windows)

```powershell
# التثبيت التفاعلي أو الصامت مع مجلد بيانات مشترك على النظام
.\sync-ds-setup-windows-amd64-v4.1.1-ds.1.exe /VERYSILENT /DATAMODE=shared
```

### 3. التشغيل المحمول وإدارة خدمة Windows (`CLI`)

```powershell
# التشغيل المباشر وفتح الواجهة على http://127.0.0.1:8384
.\sync-ds.exe

# تثبيت وتشغيل الخدمة الدائمة كمسؤول مع مجلد بيانات مخصص
.\sync-ds.exe service install --service-home="C:\SyncDS\Data" --start

# فحص وإصلاح خدمة Windows وجدار الحماية وأذونات NTFS
.\sync-ds.exe service repair --service-home="shared" --start
.\sync-ds.exe service status

# تشغيل أيقونة شريط المهام في جلسة المستخدم الحالية
.\sync-ds.exe tray
```

> [!TIP]
> إذا وُجد ملف `config.xml` بجانب `sync-ds.exe` دون تمرير `--service-home` أو `--home`، تلتقط الخدمة مسار المجلد المحمول تلقائياً عند التثبيت.

### 4. التشخيص والنسخ الاحتياطي ونشر الأسطول (`CLI`)

```powershell
# فحص شامل للهوية والمنافذ وجدار الحماية والخدمة ومساحة القرص
.\sync-ds.exe doctor
.\sync-ds.exe doctor --json

# تصدير واستعادة النسخة الاحتياطية المشفرة
.\sync-ds.exe backup export --out="D:\Backups\syncds-identity.stbackup" --passphrase="StrongPassword"
.\sync-ds.exe backup restore --in="D:\Backups\syncds-identity.stbackup" --passphrase="StrongPassword" --dry-run
.\sync-ds.exe backup restore --in="D:\Backups\syncds-identity.stbackup" --passphrase="StrongPassword"
.\sync-ds.exe backup list

# توليد سكربت نشر جاهز لتهيئة الأجهزة الجديدة بنقرة واحدة
.\sync-ds.exe deploy-kit generate --out="SyncDS-Deploy.ps1" --service-home="shared"
```

### 5. البناء من المصدر

يتطلب [Go 1.27+](https://go.dev/dl/) و[Node.js](https://nodejs.org/):

```powershell
# إعادة توليد وتضمين أصول الواجهة الرسومية والترجمات
go run build.go assets

# بناء الملف التنفيذي Sync DS
go run build.go build sync-ds
```

---

## English Overview

**Sync DS (Data Space)** is a privacy-first, continuous peer-to-peer file synchronization platform built on the Syncthing engine. Version **v4.1** delivers a redesigned **Workspace App Shell**, full bilingual **Arabic RTL & English LTR** support, zero-friction onboarding wizards, enterprise security controls, and native Windows Service/Installer/Tray tooling.

### Highlights

| Area | Capabilities |
| :--- | :--- |
| **Workspace UI v4.1** | Collapsible Sidebar (`Overview`, `Folders`, `Devices`, `Security & Tools`), unified Top Command Bar (`+ Quick Create`, `Ctrl+K` Command Palette), 5-tab mobile dock + RTL/LTR drawer, 4 themes (`Auto`, `Light`, `Dark`, `Black OLED`), and synchronized `EN`/`AR` localization with Bidi isolation. |
| **Zero-Friction Pairing** | 1-Step Add Folder (presets + `.stignore` templates + instant sharing), Zero-Friction Add Device (Nearby LAN + side-by-side `STINV1` token & QR code + collapsed Advanced options), Live Fleet Telemetry (`LAN`/`WAN`/`Relay`), and `.syncds-devices.json` roster portability. |
| **Security & Backups** | `bcrypt` PIN Quick Lock with **Admin / Read-Only Viewer RBAC** (`403 Forbidden`), tamper-evident **SHA-256 hash-chained `audit-syncds.jsonl`**, Zero-Trust **E2EE Wizard**, encrypted `.stbackup` bundles (`PBKDF2-SHA256` + `AES-256-GCM`), local snapshots, and scheduled backups. |
| **Operations & Alerts** | Conflict Manager (`.sync-conflict-*` diff & resolve), 30-day SVG Sync Analytics, Smart Disk Guard Pruner, Weekly QoS Bandwidth Schedules (`Snooze 1h`), Port/Hyper-V Conflict Detector, and **Telegram / HMAC-SHA256 Webhook / SMTP** alerts. |
| **Windows Native Tooling** | Pure-Go standalone `sync-ds-setup.exe` (`/SILENT`, `/VERYSILENT`, `/UNINSTALL`), persistent `SyncDS` Windows Service (NTFS ACLs + conflicting firewall `Block` cleanup + `HKLM` tray scope), Win32 `sync-ds tray`, `SyncDS-Deploy.ps1` fleet kit, `sync-ds doctor`, and lock-safe ECDSA self-upgrades. |

### Quick Commands

```powershell
# Run read-only system health diagnostics
.\sync-ds.exe doctor

# Install & start the Windows Service
.\sync-ds.exe service install --service-home="C:\SyncDS\Data" --start

# Build GUI assets and binary from source
go run build.go assets
go run build.go build sync-ds
```

---

## المطوّر والترخيص

- **المطوّر:** عمرو الميدان (**Amr Al-Maidan — فضاء البيانات / Data Space**)
- **مستودع GitHub الرسمي:** [github.com/Amr603241/Sync-DS](https://github.com/Amr603241/Sync-DS)
- **الإبلاغ عن المشكلات والمقترحات:** [GitHub Issues](https://github.com/Amr603241/Sync-DS/issues)
- **الترخيص:** هذا المشروع مفتوح المصدر بموجب ترخيص [Mozilla Public License 2.0 (MPL-2.0)](LICENSE)، ويعتمد في نواته على محرك المزامنة مفتوح المصدر [Syncthing](https://github.com/syncthing/syncthing).
