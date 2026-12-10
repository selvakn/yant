import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import { resolve } from 'path'

export default defineConfig({
  root: __dirname,
  plugins: [react()],
  define: { 'process.env.NODE_ENV': JSON.stringify('production') },
  build: {
    lib: { entry: resolve(__dirname, 'gen.tsx'), name: 'SvgFixtures', formats: ['iife'] },
    outDir: resolve(__dirname, 'dist'),
    emptyOutDir: true,
    rollupOptions: { output: { entryFileNames: 'gen.js', assetFileNames: 'gen.[ext]' } },
  },
})
