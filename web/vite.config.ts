import tailwind from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

// Saat `npm run dev`, API tetap dilayani server Go di :8080.
export default defineConfig({
  plugins: [react(), tailwind()],
  server: { proxy: { "/api": "http://localhost:8080", "/pay": "http://localhost:8080" } },
});
