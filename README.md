---
title: Laundry Kiloan
emoji: "\U0001F9FA"
colorFrom: blue
colorTo: cyan
sdk: docker
app_port: 8080
pinned: false
---

# Laundry Kiloan

Prototipe web lokal untuk demonstrasi layanan LaundryKiloan dan alur kerja Kasir, Petugas Cuci, Pemilik, serta Pelanggan. Aplikasi memakai Go, HTML/CSS, JavaScript sederhana, dan SQLite. Tidak perlu GitHub, hosting, atau akun layanan online.

## Menjalankan di Windows

1. Buka folder proyek ini di VS Code.
2. Buka terminal di VS Code dengan **Terminal > New Terminal**.
3. Jalankan:

   ```powershell
   go mod tidy
   go run .
   ```

   Perintah pertama mengunduh driver SQLite yang diperlukan. Perlu koneksi internet satu kali.
4. Tunggu sampai terminal menampilkan `Laundry Kiloan berjalan di http://localhost:8080`.
5. Buka `http://localhost:8080` di browser.
6. Untuk menghentikan server, fokuskan terminal lalu tekan **Ctrl+C**.

Database `laundry.db` dibuat otomatis di folder proyek. Jangan menghapusnya jika ingin mempertahankan data demo.

## Akun demo

| Peran | Nama pengguna | Kata sandi |
|---|---|---|
| Kasir | `kasir` | `kasir123` |
| Petugas Cuci | `cuci` | `cuci123` |
| Pemilik | `pemilik` | `pemilik123` |
| Pelanggan | Username saat mendaftar | Kata sandi yang dibuat sendiri |

Pelanggan dapat masuk menggunakan username atau nomor HP. Username harus 3–24 karakter, tanpa spasi. Untuk mengulang demo dari data kosong, hentikan server, lalu hapus `laundry.db` secara manual dari Explorer. Akun demo akan dibuat lagi saat aplikasi dijalankan.

## Alur demo

1. Buka Beranda, lalu masuk sebagai Kasir dan buat order dengan nama, nomor HP, serta berat.
2. Kasir dapat mengedit order yang belum dibayar/diambil, atau membatalkan order. Perubahan segera terlihat oleh Petugas Cuci.
3. Keluar, lalu masuk sebagai Petugas Cuci. Ubah status **Diterima → Dicuci → Selesai**; perubahan order Kasir terlihat di daftar yang sama.
4. Masuk kembali sebagai Kasir. Catat pembayaran minimal sebesar total biaya, lalu tandai cucian diserahkan.
5. Masuk sebagai Pemilik untuk melihat ringkasan, laporan periode, dan mengubah tarif.
6. Daftarkan akun pelanggan dengan username, nomor HP, dan kata sandi. Gunakan nomor HP yang sama seperti order agar riwayat cucian tampil.

Order yang dibatalkan ditandai **Batal** dan disembunyikan dari tindakan pemrosesan, tetapi catatannya tetap ada sebagai riwayat. Order yang sudah dibayar tidak bisa diedit atau dibatalkan supaya catatan pembayaran tetap konsisten. Kasir dapat memfilter order berdasarkan rentang tanggal atau melihat semua order.

## Catatan prototipe

- Server hanya mendengarkan di `localhost` pada komputer ini. Perangkat lain tidak dapat mengaksesnya melalui internet.
- Sesi login disimpan sementara di memori dan akan berakhir ketika server dihentikan.
- Jika database dari versi sebelumnya sudah ada, aplikasi menambahkan kolom username dan status pembatalan tanpa menghapus order lama.
- Akun demo hanya untuk pembelajaran lokal; ganti kredensial sebelum aplikasi digunakan di lingkungan nyata.
- Data pelanggan dan transaksi lokal hanya digunakan sebagai data uji. Jangan masukkan data pribadi nyata.

## Deploy Cloudflare Containers

Proyek ini sekarang menyertakan Dockerfile dan konfigurasi Cloudflare Container:

- `Dockerfile` membangun server Go.
- `wrangler.jsonc` menghubungkan Worker ke container pada port `8080`.
- `src/index.ts` menjadi proxy HTTP antara Cloudflare dan container.
- `package.json` memasang Wrangler dan package container.

Di Cloudflare Dashboard:

1. Buka **Workers & Pages**.
2. Buat atau buka aplikasi **laundry-kiloan** yang terhubung ke repository GitHub.
3. Buka **Settings > Builds**.
4. Pilih production branch dan gunakan deploy command:

   ```text
   npm run deploy
   ```

5. Pastikan root build berada pada folder utama proyek yang berisi `wrangler.jsonc` dan `Dockerfile`.
6. Simpan konfigurasi lalu lakukan deployment baru.

Database saat ini memakai SQLite melalui `DATABASE_PATH=/data/laundry.db`. Penyimpanan container dapat hilang atau berpindah saat container dimulai ulang. Untuk deployment produksi, migrasikan data dari SQLite ke Cloudflare D1 atau tambahkan penyimpanan persisten yang didukung, lalu pindahkan sesi dari memori ke penyimpanan persisten.

## Deploy gratis pada Oracle Cloud Always Free

Gunakan VM Ubuntu dan tetapkan shape Always Free. Setelah SSH ke VM:

```bash
git clone https://github.com/shobrunjamil62-tech/APK-Laundry-Kiloan.git
cd APK-Laundry-Kiloan
chmod +x deploy-oracle.sh
./deploy-oracle.sh
```

Logout dan login ulang agar grup Docker diterapkan. Jika Docker Compose belum tersedia, install ulang menggunakan `sudo apt-get install docker-compose-plugin`.

Pada Oracle Cloud Console, buka `Virtual Cloud Network > Security Lists` dan tambahkan ingress rule `0.0.0.0/0:8080` untuk TCP. Buka juga port pada VM oleh skrip `deploy-oracle.sh`.

Aplikasi dapat dibuka melalui `http://PUBLIC_IP_VM:8080`. Data SQLite disimpan pada Docker volume `laundry-data` sehingga tetap ada saat container direbuild atau restart.
