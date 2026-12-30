import { useEffect, useState } from "react";
import { Route, Routes, useLocation, useNavigate } from "react-router";
import { Layout } from "./components/Layout";
import { AuthGate, Login, Register, Verify } from "./pages/Auth";
import { GamePage } from "./pages/GamePage";
import { FriendInvite } from "./pages/FriendInvite";
import { Home } from "./pages/Home";
import { MyInvite } from "./pages/MyInvite";
import { NotFound } from "./pages/NotFound";
import { ForgotPassword, ResetPassword } from "./pages/Password";
import { Profile } from "./pages/Profile";
import { Search } from "./pages/Search";

const RESET_PATH = "/reset-password";

/** Токен из письма: сразу убираем из адреса, дальше он живёт только в памяти страницы. */
function useResetToken() {
  const { pathname, hash } = useLocation();
  const navigate = useNavigate();
  const [token, setToken] = useState<string | null>(null);
  useEffect(() => {
    if (pathname !== RESET_PATH || !hash) return;
    setToken(new URLSearchParams(hash.slice(1)).get("token"));
    navigate(RESET_PATH, { replace: true });
  }, [pathname, hash, navigate]);
  return token;
}

export function App() {
  const resetToken = useResetToken();
  return (
    <Routes>
      <Route element={<Layout />}>
        <Route index element={<Home />} />
        <Route path="search" element={<Search />} />
        <Route path="invite" element={<MyInvite />} />
        <Route path="i/:code" element={<FriendInvite />} />
        <Route path="game" element={<GamePage />} />
        <Route element={<AuthGate />}>
          <Route path="register" element={<Register />} />
          <Route path="verify" element={<Verify />} />
          <Route path="login" element={<Login />} />
        </Route>
        <Route path="forgot-password" element={<ForgotPassword />} />
        <Route
          path="reset-password"
          element={<ResetPassword key={resetToken} token={resetToken} />}
        />
        <Route path="profile" element={<Profile />} />
        <Route path="*" element={<NotFound />} />
      </Route>
    </Routes>
  );
}
