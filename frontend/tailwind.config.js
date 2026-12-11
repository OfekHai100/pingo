/** @type {import('tailwindcss').Config} */
export default {
  content: [
    "./index.html",
    "./src/**/*.{vue,js,ts,jsx,tsx}",
  ],
  darkMode: 'class',
  theme: {
    extend: {
      colors: {
        'status-up': '#10b981',
        'status-flickering': '#facc15',
        'status-down': '#ef4444',
        'dark-bg': '#0f172a',
        'dark-card': '#1e293b',
        'dark-surface': '#334155',
        'dark-border': '#475569',
        'dark-text': '#e2e8f0',
        'dark-muted': '#94a3b8',
      },
      // Smooth, natural deceleration rather than mechanical snaps
      transitionTimingFunction: {
        DEFAULT: 'cubic-bezier(0.25, 0.46, 0.45, 0.94)',
      },
    },
  },
  plugins: [
    require('tailwindcss-rtl'),
  ],
}
