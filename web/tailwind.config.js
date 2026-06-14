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
          deep: '#080D19',
          light: '#0B1426',
        },
        ink: '#F8FAFC',
        cobalt: {
          DEFAULT: '#1E5AFF',
          hover: '#0A3BCC',
        },
        blueprint: {
          DEFAULT: '#60A5FA',
          muted: 'rgba(96, 165, 250, 0.1)',
          line: 'rgba(96, 165, 250, 0.05)',
        },
        alert: {
          warn: '#FF5C00',
          success: '#00FF66',
        }
      },
      fontFamily: {
        mono: ['JetBrains Mono', 'Fira Code', 'Geist Mono', 'monospace'],
        sans: ['Space Grotesk', 'Inter', 'sans-serif'],
      },
    },
  },
  plugins: [],
}
