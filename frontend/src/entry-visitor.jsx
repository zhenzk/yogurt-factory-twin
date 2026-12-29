import React from 'react';
import {createRoot} from 'react-dom/client';
import 'antd/dist/reset.css';
import {StudioProvider} from './shared.jsx';
import Visitor from './visitor.jsx';
const host=document.getElementById('root');
createRoot(host).render(<StudioProvider><Visitor/></StudioProvider>);
