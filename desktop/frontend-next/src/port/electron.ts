export interface ElectronBrowserTab {
  target: string;
  title: string;
  url: string;
  loading: boolean;
  active: boolean;
  docked: boolean;
  poppedOut: boolean;
  number: number;
  context: string;
  certificateError?: { url: string; code: string };
}

export interface ElectronBrowserTheme {
  scheme: "light" | "dark";
  background: string;
  raised: string;
  text: string;
  muted: string;
  border: string;
  accent: string;
}

export interface ElectronBrowserBridge {
  list(): Promise<ElectronBrowserTab[]>;
  activate(target: string): Promise<boolean>;
  bounds(bounds: { x: number; y: number; width: number; height: number }): Promise<void>;
  hide(): Promise<void>;
  navigate(target: string, url: string): Promise<ElectronBrowserTab>;
  trustCertificate(target: string): Promise<ElectronBrowserTab>;
  back(target: string): Promise<void>;
  forward(target: string): Promise<void>;
  reload(target: string): Promise<void>;
  popout(target: string, number?: number): Promise<void>;
  theme(target: string, theme: ElectronBrowserTheme): Promise<void>;
  dock(target: string): Promise<void>;
  devtools(target: string): Promise<void>;
  onState(callback: (tabs: ElectronBrowserTab[]) => void): () => void;
}

interface ElectronWindow {
  reasonixElectron?: {
    platform: string;
    browser: ElectronBrowserBridge;
    preferences: {
      get(key: string): string | null;
      set(key: string, value: string): Promise<void>;
    };
  };
}

export const electronBrowser = () => (window as unknown as ElectronWindow).reasonixElectron?.browser;
export const storedPreference = (key: string) => (window as unknown as ElectronWindow).reasonixElectron?.preferences.get(key) ?? localStorage.getItem(key);
export const savePreference = (key: string, value: string) => {
  localStorage.setItem(key, value);
  void (window as unknown as ElectronWindow).reasonixElectron?.preferences.set(key, value);
};
