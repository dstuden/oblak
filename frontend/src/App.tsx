import { BrowserRouter, Route, Routes } from 'react-router';
import { Layout } from './components/Layout';
import { RequireAuth } from './components/RequireAuth';
import { DeploymentDetailPage } from './pages/DeploymentDetailPage';
import { LoginPage } from './pages/LoginPage';
import { NewDeploymentPage } from './pages/NewDeploymentPage';
import { ProjectDetailPage } from './pages/ProjectDetailPage';
import { ProjectsPage } from './pages/ProjectsPage';
import { RegisterPage } from './pages/RegisterPage';

export function App() {
  return (
    <BrowserRouter>
      <Routes>
        <Route path="/login" element={<LoginPage />} />
        <Route path="/register" element={<RegisterPage />} />
        <Route element={<RequireAuth />}>
          <Route element={<Layout />}>
            <Route index element={<ProjectsPage />} />
            <Route path="/projects/:id" element={<ProjectDetailPage />} />
            <Route path="/projects/:id/deployments/new" element={<NewDeploymentPage />} />
            <Route path="/deployments/:id" element={<DeploymentDetailPage />} />
          </Route>
        </Route>
      </Routes>
    </BrowserRouter>
  );
}
