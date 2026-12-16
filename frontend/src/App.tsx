import { BrowserRouter, Route, Routes } from 'react-router';
import { Layout } from './components/Layout';
import { PublicLayout } from './components/PublicLayout';
import { RequireAuth } from './components/RequireAuth';
import { DeploymentDetailPage } from './pages/DeploymentDetailPage';
import { DocsPage } from './pages/DocsPage';
import { HostDetailPage } from './pages/HostDetailPage';
import { HostsPage } from './pages/HostsPage';
import { LandingPage } from './pages/LandingPage';
import { LoginPage } from './pages/LoginPage';
import { NewDeploymentPage } from './pages/NewDeploymentPage';
import { PricingPage } from './pages/PricingPage';
import { ProfilePage } from './pages/ProfilePage';
import { ProjectDetailPage } from './pages/ProjectDetailPage';
import { ProjectsPage } from './pages/ProjectsPage';
import { RegisterPage } from './pages/RegisterPage';

export function App() {
  return (
    <BrowserRouter>
      <Routes>
        {/* Public site: viewable logged in or out. */}
        <Route element={<PublicLayout />}>
          <Route index element={<LandingPage />} />
          <Route path="/pricing" element={<PricingPage />} />
          <Route path="/docs" element={<DocsPage />} />
        </Route>

        <Route path="/login" element={<LoginPage />} />
        <Route path="/register" element={<RegisterPage />} />

        {/* The app: logged-in Users only. */}
        <Route element={<RequireAuth />}>
          <Route element={<Layout />}>
            <Route path="/projects" element={<ProjectsPage />} />
            <Route path="/projects/:id" element={<ProjectDetailPage />} />
            <Route path="/projects/:id/deployments/new" element={<NewDeploymentPage />} />
            <Route path="/deployments/:id" element={<DeploymentDetailPage />} />
            <Route path="/hosts" element={<HostsPage />} />
            <Route path="/hosts/:id" element={<HostDetailPage />} />
            <Route path="/profile" element={<ProfilePage />} />
          </Route>
        </Route>
      </Routes>
    </BrowserRouter>
  );
}
