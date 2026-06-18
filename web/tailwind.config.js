/** @type {import('tailwindcss').Config} */
export default {
  content: [
    "./index.html",
    "./src/**/*.{js,ts,jsx,tsx}",
  ],
  theme: {
    extend: {
      colors: {
        void: {
          deep:  'var(--forma-void-deep)',
          light: 'var(--forma-void-light)',
        },
        ink: 'var(--forma-ink)',
        cobalt: {
          DEFAULT: 'var(--forma-cobalt)',
          hover:   'var(--forma-cobalt-hover)',
        },
        blueprint: {
          DEFAULT: 'var(--forma-blueprint)',
          muted:   'var(--forma-blueprint-muted)',
          line:    'var(--forma-blueprint-line)',
        },
        alert: {
          warn:    '#FF5C00',
          success: 'var(--forma-alert-success)',
        },
      },
      fontFamily: {
        mono: ['JetBrains Mono', 'Fira Code', 'Geist Mono', 'monospace'],
        sans: ['Space Grotesk', 'Inter', 'sans-serif'],
      },
    },
  },
  plugins: [],
}
