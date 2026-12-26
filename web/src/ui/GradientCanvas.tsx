import { useEffect, useRef } from "react";
import { gradient, push, vertex } from "./shader";

// Biru laut, mint, dan navy dari logo. Ganti tiga warna ini untuk mengubah semua gradien.
const COLORS = [0.0392, 0.4353, 0.5608, 0.1843, 0.851, 0.6902, 0.0078, 0.1059, 0.2588];

function program(gl: WebGL2RenderingContext, fragment: string) {
    const p = gl.createProgram();
    for (const [type, src] of [[gl.VERTEX_SHADER, vertex], [gl.FRAGMENT_SHADER, fragment]] as const) {
        const s = gl.createShader(type)!;
        gl.shaderSource(s, src);
        gl.compileShader(s);
        gl.attachShader(p, s);
    }
    gl.bindAttribLocation(p, 0, "a_position");
    gl.linkProgram(p);
    if (!gl.getProgramParameter(p, gl.LINK_STATUS)) return null;
    const at = new Map<string, WebGLUniformLocation | null>();
    return {
        p,
        u: (name: string) => {
            if (!at.has(name)) at.set(name, gl.getUniformLocation(p, name));
            return at.get(name)!;
        },
    };
}

/** Gradien WebGL yang mengisi induknya. Berhenti saat di luar layar; tanpa WebGL2 latar navy tetap tampil.
 *  Dengan `liquid`, permukaannya mengalir mengikuti kursor dan beriak saat diklik. */
export function GradientCanvas({ seed = 0, liquid = false }: { seed?: number; liquid?: boolean }) {
    const ref = useRef<HTMLCanvasElement>(null);

    useEffect(() => {
        const canvas = ref.current!;
        const host = canvas.parentElement!;
        const gl = canvas.getContext("webgl2", { antialias: false, alpha: false, powerPreference: "low-power" });
        if (!gl) return;
        const main = program(gl, gradient);
        const trail = gl.getExtension("EXT_color_buffer_float") ? program(gl, push) : null;
        if (!main) return;

        gl.bindBuffer(gl.ARRAY_BUFFER, gl.createBuffer());
        gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1, -1, 3, -1, -1, 3]), gl.STATIC_DRAW);
        gl.enableVertexAttribArray(0);
        gl.vertexAttribPointer(0, 2, gl.FLOAT, false, 0, 0);

        // Dua tekstur kecil dipakai bergantian untuk jejak kursor.
        const TW = 256, TH = 144;
        const targets = [0, 1].map(() => {
            const tex = gl.createTexture();
            gl.bindTexture(gl.TEXTURE_2D, tex);
            if (trail) gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA16F, TW, TH, 0, gl.RGBA, gl.HALF_FLOAT, null);
            else gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, 1, 1, 0, gl.RGBA, gl.UNSIGNED_BYTE, new Uint8Array(4));
            for (const k of [gl.TEXTURE_MIN_FILTER, gl.TEXTURE_MAG_FILTER]) gl.texParameteri(gl.TEXTURE_2D, k, gl.LINEAR);
            for (const k of [gl.TEXTURE_WRAP_S, gl.TEXTURE_WRAP_T]) gl.texParameteri(gl.TEXTURE_2D, k, gl.CLAMP_TO_EDGE);
            const fb = gl.createFramebuffer();
            gl.bindFramebuffer(gl.FRAMEBUFFER, fb);
            gl.framebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, tex, 0);
            return { tex, fb };
        });

        const still = matchMedia("(prefers-reduced-motion: reduce)").matches;
        const mouse = { x: 0, y: 0, vx: 0, vy: 0, on: 0, tap: 0 };
        // Riak yang masih hidup, terlama di depan. Tidak ada yang dihapus sebelum selesai.
        const LIFE = 2.8, MAX = 32, SPEED = 0.42;
        let drops: { x: number; y: number; age: number; phase: number }[] = [];
        const packed = new Float32Array(MAX * 4);
        let raf = 0, last = 0, time = 0, flip = 0, visible = false, ratio = 1;

        const draw = (now: number) => {
            const dt = last ? Math.min(Math.max(now - last, 0) / 1000, 0.05) : 1 / 60;
            last = now;
            time += dt;
            for (const d of drops) d.age += dt;
            drops = drops.filter((d) => d.age < LIFE);
            drops.forEach((d, i) => packed.set([d.x, d.y, d.age, d.phase], i * 4));
            // Dorongan klik dilepas bertahap supaya tidak menyentak.
            const tap = mouse.tap * (1 - Math.exp(-dt * 10));
            mouse.tap -= tap;
            if (trail && !still) {
                gl.useProgram(trail.p);
                gl.bindFramebuffer(gl.FRAMEBUFFER, targets[1 - flip].fb);
                gl.bindTexture(gl.TEXTURE_2D, targets[flip].tex);
                gl.viewport(0, 0, TW, TH);
                gl.uniform2f(trail.u("u_resolution"), TW, TH);
                gl.uniform4f(trail.u("u_mouse"), mouse.x, mouse.y, mouse.vx, mouse.vy);
                gl.uniform1f(trail.u("u_dt"), dt);
                gl.uniform1f(trail.u("u_hover"), mouse.on);
                gl.uniform1f(trail.u("u_liquid"), +liquid);
                gl.uniform1f(trail.u("u_tap"), tap);
                gl.drawArrays(gl.TRIANGLES, 0, 3);
                flip = 1 - flip;
                mouse.vx = mouse.vy = 0;
            }
            gl.useProgram(main.p);
            gl.bindFramebuffer(gl.FRAMEBUFFER, null);
            gl.bindTexture(gl.TEXTURE_2D, targets[flip].tex);
            gl.viewport(0, 0, canvas.width, canvas.height);
            gl.uniform3fv(main.u("u_colors"), COLORS);
            gl.uniform1f(main.u("u_liquid"), +liquid);
            gl.uniform1i(main.u("u_count"), drops.length);
            gl.uniform4fv(main.u("u_drops"), packed);
            gl.uniform1f(main.u("u_seed"), seed);
            gl.uniform1f(main.u("u_time"), time);
            gl.uniform1f(main.u("u_pixelRatio"), ratio);
            gl.uniform2f(main.u("u_resolution"), canvas.width, canvas.height);
            gl.drawArrays(gl.TRIANGLES, 0, 3);
            if (!still && visible) raf = requestAnimationFrame(draw);
        };
        const start = () => {
            cancelAnimationFrame(raf);
            last = 0;
            raf = requestAnimationFrame(draw);
        };

        const ro = new ResizeObserver(() => {
            ratio = Math.min(devicePixelRatio, 1.5);
            canvas.width = Math.max(1, Math.round(canvas.clientWidth * ratio));
            canvas.height = Math.max(1, Math.round(canvas.clientHeight * ratio));
            // Mengubah ukuran mengosongkan kanvas, jadi langsung digambar di frame yang sama supaya tidak berkedip.
            cancelAnimationFrame(raf);
            if (visible) draw(performance.now());
        });
        const io = new IntersectionObserver(([e]) => {
            visible = e.isIntersecting;
            if (visible) start();
            else cancelAnimationFrame(raf);
        });
        const move = (e: PointerEvent) => {
            const r = canvas.getBoundingClientRect();
            const x = (e.clientX - r.left) / r.width, y = 1 - (e.clientY - r.top) / r.height;
            if (mouse.on) { mouse.vx += x - mouse.x; mouse.vy += y - mouse.y; }
            mouse.x = x; mouse.y = y; mouse.on = 1;
        };
        const down = (e: PointerEvent) => {
            if (still || e.button !== 0) return;
            move(e);
            mouse.tap = Math.min(mouse.tap + 0.9, 1.2);
            if (drops.length === MAX) return;
            // Klik beruntun ikut irama riak sebelumnya, jadi saling menguatkan dan tidak saling meniadakan.
            const last = drops.at(-1);
            drops.push({ x: mouse.x, y: mouse.y, age: 0, phase: last && last.age < 0.7 ? last.phase + last.age * SPEED : 0 });
        };
        const leave = () => { mouse.on = 0; };
        ro.observe(canvas);
        io.observe(canvas);
        host.parentElement?.addEventListener("pointermove", move);
        host.parentElement?.addEventListener("pointerleave", leave);
        if (liquid) host.parentElement?.addEventListener("pointerdown", down);
        return () => {
            cancelAnimationFrame(raf);
            ro.disconnect();
            io.disconnect();
            host.parentElement?.removeEventListener("pointermove", move);
            host.parentElement?.removeEventListener("pointerleave", leave);
            host.parentElement?.removeEventListener("pointerdown", down);
        };
    }, [seed, liquid]);

    return <div className="gradient" aria-hidden="true"><canvas ref={ref} /></div>;
}
