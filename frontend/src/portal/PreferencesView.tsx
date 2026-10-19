import { useEffect, useState } from "react";
import { themes } from "../themes";
import { ErrorMessage, Field } from "./common";
import { clearLegacyData } from "./LegacyProfiles";
import { useTerminalPreferences } from "./TerminalPreferences";

export function PreferencesView({ error }: { error: string }) {
  const prefs = useTerminalPreferences();
  const [theme, setTheme] = useState(prefs.theme);
  const [fontSize, setFontSize] = useState(prefs.fontSize);

  useEffect(() => {
    setTheme(prefs.theme);
    setFontSize(prefs.fontSize);
  }, [prefs.theme, prefs.fontSize]);

  return (
    <section>
      <h1>表示設定</h1>
      <p>このユーザーの設定として保存します。端末に反映します。</p>
      <ErrorMessage message={error || prefs.error} />
      <form
        className="portal-card"
        onSubmit={(e) => {
          e.preventDefault();
          prefs.save({ theme, font_size: fontSize });
        }}
      >
        <Field label="テーマ">
          <select value={theme} onChange={(e) => setTheme(e.target.value)}>
            {Object.entries(themes).map(([key, value]) => (
              <option key={key} value={key}>
                {value.name}
              </option>
            ))}
          </select>
        </Field>
        <Field label="文字サイズ">
          <input
            type="number"
            min={8}
            max={32}
            value={fontSize}
            onChange={(e) => setFontSize(Number(e.target.value))}
          />
        </Field>
        <button>保存</button>
      </form>
      <div className="portal-card">
        <h2>旧ブラウザデータの消去</h2>
        <p>
          以前の鍵・接続トークン・プロファイルは新しい接続では使用しません。必要な接続先を管理者に登録してもらった後、旧データを消去できます。
        </p>
        <button onClick={clearLegacyData}>旧データを消去</button>
      </div>
    </section>
  );
}
