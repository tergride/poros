import { defineConfig } from 'vite'

import base from './vite.config'

export default defineConfig({
  ...base,
  build: {
    ...base.build,
    outDir: 'build-android',
    rolldownOptions: { input: 'android.html' },
  },
})
