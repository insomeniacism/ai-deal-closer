/** Kolom rupiah dengan pemisah ribuan. */
export function MoneyInput({ value, onChange, name, optional }: { value: number; onChange: (n: number) => void; name?: string; optional?: boolean }) {
  return (
    <span className="money">
      <span aria-hidden="true">Rp</span>
      <input
        name={name} inputMode="numeric" autoComplete="off" required={!optional} value={value || optional ? value.toLocaleString("id-ID") : ""}
        onChange={(e) => onChange(Math.min(100_000_000_000, Number(e.target.value.replace(/\D/g, ""))))}
      />
    </span>
  );
}
