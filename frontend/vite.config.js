import {defineConfig} from 'vite';
import {fileURLToPath} from 'node:url';
import path from 'node:path';
const root=path.dirname(fileURLToPath(import.meta.url));
const pages=['platform','factory','studio-workshop','studio-runtime-page','studio-visit-page'];
export default defineConfig({
 root,base:'/',publicDir:false,
 build:{outDir:path.join(root,'dist'),emptyOutDir:true,sourcemap:false,target:'es2020',
   rollupOptions:{input:Object.fromEntries(pages.map(p=>[p,path.join(root,p+'.html')])),output:{entryFileNames:'ui/[name]-[hash].js',chunkFileNames:'ui/chunk-[hash].js',assetFileNames:'ui/[name]-[hash][extname]'}}}
});
