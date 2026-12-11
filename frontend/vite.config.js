import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import path from 'path'

// https://vitejs.dev/config/
export default defineConfig({
  plugins: [vue()],
  resolve: {
    alias: {
      '@': path.resolve(__dirname, './src'),
    },
  },
  // Disable external font loading for air-gapped environment
  css: {
    preprocessorOptions: {
      scss: {
        additionalData: `
          $font-display: swap;
          $font-family-base: 'CustomHebrewFont', sans-serif;
        `,
      },
    },
  },
  // Configure server for local development
  server: {
    // Expose only the frontend to the LAN. API, WebSocket, and Grafana traffic
    // remains proxied to the loopback-only backend below.
    host: '0.0.0.0',
    port: 5173, // Changed from 3000 to avoid permission issues
    proxy: {
      '/api': {
        target: 'http://localhost:8080',
        changeOrigin: true,
      },
      '/ws': {
        target: 'ws://localhost:8080',
        ws: true,
      },
      '/grafana': {
        target: 'http://localhost:8080',
        changeOrigin: true,
      },
    },
  },
})
