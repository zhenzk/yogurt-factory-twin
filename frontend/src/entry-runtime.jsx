import React from 'react';
import {createRoot} from 'react-dom/client';
import 'antd/dist/reset.css';
import {StudioProvider} from './shared.jsx';
import Runtime from './runtime.jsx';
const host=document.getElementById('root');
createRoot(host).render(<StudioProvider><Runtime/></StudioProvider>);
