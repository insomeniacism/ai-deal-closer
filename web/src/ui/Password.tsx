import { useState, type InputHTMLAttributes } from "react";
import { Icon } from "./Icon";

/** Kolom password dengan tombol mata dan pengingat Caps Lock. Beri `id` supaya labelnya terhubung. */
export function PasswordInput(props: InputHTMLAttributes<HTMLInputElement> & { id: string }) {
  const [shown, setShown] = useState(false);
  const [caps, setCaps] = useState(false);
  return (
    <>
      <span className="secret">
        <input
          {...props} type={shown ? "text" : "password"} spellCheck={false} autoCapitalize="none"
          onKeyUp={(e) => setCaps(e.getModifierState("CapsLock"))} onBlur={() => setCaps(false)}
        />
        {/* Kursor ketik tetap di kolomnya saat tombol ini ditekan. */}
        <button type="button" aria-label={shown ? "Sembunyikan ketikan" : "Tampilkan ketikan"} aria-controls={props.id}
          onMouseDown={(e) => e.preventDefault()} onClick={() => setShown(!shown)}><Icon name={shown ? "eyeOff" : "eye"} size={18} /></button>
      </span>
      {caps && <small role="status">Caps Lock menyala</small>}
    </>
  );
}
