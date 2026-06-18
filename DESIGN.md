Forma: Design Language System
Theme: Glass Schematic (Blueprint + Sharp-Edged Glassmorphism)

Overview
Forma is a pro-tier engineering tool. The design language is "Glass Schematic" — combining technical drafting blueprints with brutalist, sharp-edged glassmorphism. It feels futuristic, precise, and highly capable. Two theme variants share this language:

• Dark theme (default) — "Cyanotype Blueprint": The void. Deep space. Glowing blue light in darkness. White/cyan on deep cobalt, like a photographic blueprint.
• Light theme — "Engineering Drawing": The drafting table. Clear daylight. Sharp cobalt lines on brilliant white, like an engineering drawing on paper.

Both themes retain all Glass Schematic principles (0px radii, monospace, crosshairs, grid) — only the surface palette changes.


Dark Theme Palette ("Cyanotype Blueprint")
The Void (Background): #080D19 to #0B1426 (Deep Cobalt/Navy)
The Grid (Subtle Base): rgba(96, 165, 250, 0.15) / rgba(96, 165, 250, 0.05)
The Ink (Primary Text): #F8FAFC (Crisp White)
The Blueprint (Accents/Borders): #60A5FA (Blue-400 / Cyan)
The Glass (Translucent Panels): rgba(11, 20, 38, 0.60) with heavy backdrop blur
The Alert (Execution/Success): #FF5C00 (Neon Amber) / #00FF66 (Laser Green)
The Cobalt (CTA Buttons): #1E5AFF


Light Theme Palette ("Engineering Drawing")
The Paper (Background): #EBF0FB (Drafting vellum — cool white, slightly blue-tinted)
The Board (Panel BG): #F5F8FF (Near-white, barely blue)
The Ink (Primary Text): #0B1426 (Deep navy — India ink on white)
The Blueprint (Accents/Borders): #1B58FF (Rich cobalt — Prussian blue drafting ink)
The Glass (Translucent Panels): rgba(255, 255, 255, 0.75) with heavy backdrop blur
The Grid: rgba(27, 88, 255, 0.10) / rgba(27, 88, 255, 0.04) (subtle cobalt on white)
The Alert: #FF5C00 (Neon Amber) / #00A843 (Forest Green — darker for light bg readability)
The Cobalt (CTA Buttons): #1B58FF (same cobalt, always white text)

Theme switching is done via data-theme="light" on <html>. All color values are CSS custom properties
(--forma-*) defined in index.css, which Tailwind utilities reference. Toggle is stored in localStorage.


Typography
Must feel machine-typed or engineered — identical across both themes.

Headers & Labels: Space Grotesk or Inter (All-caps, wide tracking/letter-spacing)
Code, Inputs, Data Tables: JetBrains Mono, Fira Code, or Geist Mono


Core UI Components
The Canvas (Background): A 1px repeating linear-gradient grid (cyan on dark / cobalt on light)
Sharp Glass Panels:
  Absolutely 0px border-radius. No soft corners.
  Heavy backdrop-filter: blur(16px).
  1px solid translucent border (cyan on dark / cobalt on light), optional 2px bright left border for structural emphasis.
Crosshairs & Nodes: Tiny + markers or border brackets at the corners of panels to simulate CAD bounding boxes.
Buttons: Sharp rectangular bounding boxes that light up with an accent outline and corner crosshairs on hover.
Scan Line: A subtle horizontal sweep animation across the viewport.
Logo: A mechanical drafting tool (Compass or Pantograph) drawn in intersecting, glowing white/cyan wireframe
on a navy blueprint grid, representing precision, JIT creation, and modularity.


JIT Tool UI Design Reference
Generated tool UIs render inside a sandboxed iframe. The host injects these CSS variables, which automatically
reflect the active theme — use them instead of hardcoded colors:

  --gs-bg         Main background (dark: #080D19 / light: #EBF0FB)
  --gs-panel      Card / panel background (dark: #0B1426 / light: #F5F8FF)
  --gs-ink        Primary text (dark: #F8FAFC / light: #0B1426)
  --gs-blueprint  Accent / brand color (dark: #60A5FA / light: #1B58FF)
  --gs-border     Border color with opacity (dark: rgba(96,165,250,0.15) / light: rgba(27,88,255,0.20))
  --gs-muted      Subtle fill (dark: rgba(96,165,250,0.08) / light: rgba(27,88,255,0.08))

Host-enforced rules (cannot override):
  * { border-radius: 0 !important }   — no rounded corners anywhere

Mini design system (also injected by host):
  input/select/textarea  — var(--gs-bg) bg, var(--gs-border) border, var(--gs-ink) text, focus on var(--gs-blueprint)
  button                 — var(--gs-blueprint) bg, #ffffff text, uppercase tracked, no border
  label                  — 10px, uppercase, letter-spacing 0.1em, color var(--gs-blueprint)
  .panel                 — var(--gs-panel) bg + var(--gs-border) border

Tailwind CDN is loaded inside each tool iframe. Use layout utilities freely but set colors via --gs-* inline
styles. The aesthetic should be technical and minimal — no rounded/bubbly consumer UI patterns.
