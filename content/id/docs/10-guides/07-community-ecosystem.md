---
title: Ekosistem Komunitas & Pembuatan Plugin
description: Cara membangun, memverifikasi, dan mempublikasikan adapter, plugin CLI, paket UI, dan template starter komunitas di ekosistem Krewire.
---

# Ekosistem Komunitas & Pembuatan Plugin

Krewire memisahkan inti berbasis standard library Go murni (`krewire`) dari ekosistem komunitas terbuka berupa adapter, plugin CLI, paket komponen UI, dan template starter. Siapa pun dapat membangun dan mendistribusikan fitur untuk Krewire tanpa perlu melakukan fork pada toolchain inti.

## 1. Jalur Ekstensibilitas

### Plugin CLI Eksternal (`krew-<name>`)

Saat Anda menjalankan `krew <name> [args...]`, CLI `krew` secara otomatis memeriksa `~/.krew/plugins` (`$KREW_PLUGIN_DIR`) dan `PATH` untuk mencari executable bernama `krew-<name>` lalu meneruskan argumen, I/O standar, serta exit code-nya.

Buat, verifikasi, dan pasang kerangka awal plugin dalam hitungan detik:

```bash
krew plugin new hello
krew plugin verify ./krew-hello
krew plugin install ./krew-hello
krew hello
```

Kelola plugin terpasang dengan `krew plugin list` dan `krew plugin remove hello`. Anda juga dapat memasang plugin modul Go jarak jauh secara langsung melalui `krew plugin install github.com/owner/krew-hello@latest`.

### Modul Port & Adapter Hub

Driver database pihak ketiga, backend cache, dan bridge frontend mengimplementasikan interface inti (seperti `orm.DB`, `cache.Driver`, atau `storage.Provider`) serta mengikuti kontrak `github.com/krewire/hub/plugin`. Author komunitas dapat mempublikasikan modul Go di repositori mereka sendiri dan mendaftarkannya ke indeks ekosistem.

### Paket UI `.kiw` & Template Starter

- **Paket UI**: Kemas komponen `.kiw` yang dapat dipakai ulang sebagai modul Go standar dan kelola dengan `krew pkg`.
- **Template Starter**: Publikasikan repositori Git yang kompatibel dengan `krew new <project> --template <git-url>`.

## 2. Registry & Penemuan Ekosistem

Indeks registry komunitas terkurasi dihosting secara statis di `https://krewire.github.io/registry/ecosystem.json`.

Cari paket langsung dari CLI:

```bash
krew plugin search postgres
krew plugin search --json
```

Untuk mendaftarkan paket komunitas ke registry, buka Pull Request ke `krewire/krewire.github.io` dengan menambahkan entri pada `public/registry/ecosystem.json` yang memuat `name`, `kind` (`plugin`, `adapter`, `ui`, atau `template`), `module`, `repo`, `description`, `license`, serta status verifikasi konformans.

## 3. Daftar Periksa Konformans & Keamanan

Paket komunitas yang menargetkan lencana `verified-community` wajib memenuhi:

- **Build Go Murni**: Terkompilasi bersih dengan `CGO_ENABLED=0 go build ./...`.
- **Kebersihan Statis**: Lulus `gofmt -l .`, `go vet ./...`, dan `go test ./...`.
- **Nol Rahasia Tertanam**: Membaca kredensial secara dinamis dari environment variable atau `.env`.
- **Layering Satu Arah**: Tidak pernah mengimpor internal platform layer atas (`auth`, `cloud`, `dash`).

## 4. Tata Kelola Terbuka: RFC & Working Groups

- **RFC Terbuka**: Penambahan atau perubahan kontrak interface inti (Layer 1–3) didiskusikan secara terbuka melalui GitHub Discussions sebelum distabilkan.
- **Working Groups**: Kontributor mengorganisasi diri sesuai domain, termasuk Runtime & Web, Hub & Data Adapters, UI & Sistem Desain `.kiw`, CLI & Agent Tooling, serta Dokumentasi & i18n.
- **Jaminan Open-Core Permanen**: Layer inti (Layer 0 hingga Layer 3) tetap berlisensi MIT selamanya sehingga author komunitas dapat membangun dan merilis ekstensi dengan kepastian jangka panjang.
