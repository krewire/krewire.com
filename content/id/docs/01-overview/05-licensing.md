---
title: "Lisensi"
description: "Inventaris lisensi repositori terverifikasi di ekosistem Krewire, klasifikasi tier open-core di model, serta aturan yang melindungi inti gratis."
date: "2026-12-02"
---

# Lisensi

Krewire disusun dengan batas **open-core**: pustaka fondasi, sistem UI, framework TUI, runtime agen, serta portal publiknya dirilis di bawah **MIT License**, sementara layanan platform enterprise dan tier komersial masa depan diklasifikasikan secara terpisah.

---

## 1. Inventaris Lisensi Repositori

Berdasarkan berkas `LICENSE` yang terdapat pada masing-masing repositori:

| Repositori | Lapisan | Berkas `LICENSE` | Catatan |
| :--- | :--- | :--- | :--- |
| `krewire` | Layer 1–2 | MIT License | 35 modul pustaka standar Go fondasional (`Copyright (c) 2026 Krewire Contributors`) |
| `hub` | Layer 2 | MIT License | 9 modul port & adapter (driver database & bridge kompiler frontend) |
| `ui` | Layer 2 | MIT License | 11 modul UI (komponen `.kiw`, KrewireCSS, KrewireJS) |
| `tui` | Layer 2 | MIT License | 2 modul UI terminal (`core`, `term`) |
| `agent` (`agent/core`) | Layer 2 | MIT License | Engine agen AI otonom dan runtime tata kelola SDLC |
| `krew` | Layer 3 | Proprietary License | Toolchain CLI terpadu (`krew/LICENSE`; batas open-core dijelaskan di [Open Core & Licensing](/guides/open-core-and-licensing)) |
| `auth` | Layer 4 | MIT License | Platform IAM enterprise (repositori platform privat) |
| `cloud` | Layer 4 | MIT License | PaaS hybrid & control plane multi-tenant (repositori platform privat) |
| `dash` | Layer 5 | MIT License | Workspace pengembangan virtual & control plane (repositori platform privat) |
| `internal` | Layer 5 | MIT License | Pusat pengetahuan rekayasa & ADR privat |
| `krewire.com` | Layer 5 | MIT License | Situs resmi, portal dokumentasi, dan server `mcp` |
| `krewire.github.io` | Layer 5 | MIT License | Portal komunitas dan sponsorship open-source |

---

## 2. Klasifikasi Tier Open-Core (`model`)

Paket `model` mendefinisikan empat tier berurutan — `free` → `pro` → `team` → `enterprise` — yang dapat diperiksa atau diverifikasi pada proyek mana pun menggunakan CLI `krew`:

```bash
krew tier
krew tier --json
krew tier --check free
```

| Tier | Status Saat Ini |
| :--- | :--- |
| **`free`** | Aktif. Mencakup seluruh inti open-source publik (`model.TierFree`), berlisensi MIT. |
| **`pro`** | Baru didefinisikan sebagai klasifikasi saja. Belum ada paket, ketentuan lisensi komersial, maupun harga yang dipublikasikan. |
| **`team`** | Baru didefinisikan sebagai klasifikasi saja. Belum ada paket, ketentuan lisensi komersial, maupun harga yang dipublikasikan. |
| **`enterprise`** | Baru didefinisikan sebagai klasifikasi saja. Belum ada paket, ketentuan lisensi komersial, kontrak, maupun harga yang dipublikasikan. |

> [!NOTE]
> Harga, perjanjian lisensi komersial, dan SLA dukungan untuk tier `pro`, `team`, dan `enterprise` **belum ditetapkan**.

---

## 3. Aturan Desain yang Melindungi Inti Gratis

Krewire menegakkan tiga aturan arsitektural pada batas open-core:

1. **Nol Runtime Lock-In:** Proyek yang hanya mereferensikan paket `free` harus dapat di-build, di-deploy, dan dijalankan tanpa kunci lisensi, masa percobaan (trial), maupun panggilan ke server cloud eksternal.
2. **Batas Pembungkus Aditif:** Modul komersial di masa depan boleh membungkus, memperkuat, atau mengoptimalkan modul `free`, tetapi tidak boleh menjadi prasyarat bagi modul `free`.
3. **Subset Hierarki Ketat:** Setiap tier adalah superset ketat dari tier di bawahnya (`free` ⊂ `pro` ⊂ `team` ⊂ `enterprise`).

Untuk detail lengkap, lihat [Open Core & Licensing](/guides/open-core-and-licensing).

---

## Langkah Selanjutnya

- Lanjutkan ke [**1.6 Panduan Kontribusi →**](/overview/contributing)
- Atau telusuri [**1.7 Sponsorship →**](/overview/sponsorship)
