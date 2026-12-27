import { defineConfig } from 'vite'

import base from './vite.config'

export default defineConfig({
  ...base,
  build: {
    ...base.build,
    // The original Android 10 WebView predates optional chaining.
    target: 'chrome74',
    outDir: 'build-android',
    rolldownOptions: { input: 'android.html' },
  },
})
