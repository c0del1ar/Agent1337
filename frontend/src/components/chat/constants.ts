/**
 * Baris log yang diminta saat foldout dibuka untuk task dari riwayat.
 * Sama dengan tail yang dipakai drawer task; cukup untuk melihat akhir
 * eksekusi tanpa menarik seluruh log.
 */
export const LOG_TAIL_LINES = 300;

/**
 * Baris log yang dirender di foldout. Terminal-nya bertinggi tetap dan
 * bisa digulir, tapi merender ribuan baris DOM untuk satu tool row membuat
 * percakapan panjang tersendat — yang terlihat hanya bagian akhirnya.
 */
export const LOG_RENDER_MAX = 200;

/**
 * Batas teks live yang dirender. Reasoning model bisa puluhan ribu
 * karakter, dan div `pre-wrap` sebesar itu di-layout ulang setiap frame —
 * biaya yang tumbuh seiring panjang pikirannya. Blok live memang hanya
 * jendela ekor (yang sedang dipikirkan sekarang); teks lengkap ada di
 * riwayat setelah giliran selesai.
 */
export const LIVE_THOUGHT_TAIL = 4000;
