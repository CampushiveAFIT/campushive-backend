import { useEffect, useRef, type RefObject } from 'react';

interface HoneycombCanvasProps {
  /** Container that receives pointer events (e.g. the hero <aside>) */
  containerRef: RefObject<HTMLElement | null>;
}

interface HexCell {
  cx: number;
  cy: number;
  /** 0 = resting (lime), 1 = rotated & filled black */
  energy: number;
  target: number;
}

const HEX_RADIUS = 32;
const HEX_WIDTH = Math.sqrt(3) * HEX_RADIUS; // ~55.4px
const ROW_STEP = HEX_RADIUS * 1.5; // 48px
const INFLUENCE_RADIUS = 108;

function drawHexPath(
  ctx: CanvasRenderingContext2D,
  radius: number,
) {
  ctx.beginPath();
  for (let i = 0; i < 6; i++) {
    const angle = (Math.PI / 3) * i - Math.PI / 2; // pointy-top
    const x = radius * Math.cos(angle);
    const y = radius * Math.sin(angle);
    if (i === 0) ctx.moveTo(x, y);
    else ctx.lineTo(x, y);
  }
  ctx.closePath();
}

export function HoneycombCanvas({ containerRef }: HoneycombCanvasProps) {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);

  useEffect(() => {
    const canvas = canvasRef.current;
    const container = containerRef.current;
    if (!canvas || !container) return;

    const ctx = canvas.getContext('2d');
    if (!ctx) return;

    const reduceMotion = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
    const finePointer = window.matchMedia('(hover: hover) and (pointer: fine)').matches;

    let width = 0;
    let height = 0;
    let dpr = Math.min(window.devicePixelRatio || 1, 2);
    let cells: HexCell[] = [];
    let pointerX = -9999;
    let pointerY = -9999;
    let pointerActive = false;
    let scrollOffset = window.scrollY;
    let targetScrollOffset = window.scrollY;
    let rafId: number | null = null;

    const buildGrid = () => {
      const rect = container.getBoundingClientRect();
      width = Math.max(1, rect.width);
      height = Math.max(1, rect.height);
      dpr = Math.min(window.devicePixelRatio || 1, 2);

      canvas.width = Math.floor(width * dpr);
      canvas.height = Math.floor(height * dpr);
      canvas.style.width = `${width}px`;
      canvas.style.height = `${height}px`;

      const cols = Math.ceil(width / HEX_WIDTH) + 3;
      const rows = Math.ceil(height / ROW_STEP) + 4;
      const nextCells: HexCell[] = [];

      for (let row = -1; row < rows; row++) {
        const xOffset = (row & 1) !== 0 ? HEX_WIDTH / 2 : 0;
        for (let col = -1; col < cols; col++) {
          nextCells.push({
            cx: col * HEX_WIDTH + xOffset,
            cy: row * ROW_STEP,
            energy: 0,
            target: 0,
          });
        }
      }
      cells = nextCells;
    };

    const renderFrame = () => {
      rafId = null;
      let needsAnotherFrame = false;

      // Smooth scroll parallax interpolation
      const scrollDiff = targetScrollOffset - scrollOffset;
      if (!reduceMotion && Math.abs(scrollDiff) > 0.2) {
        scrollOffset += scrollDiff * 0.14;
        needsAnotherFrame = true;
      } else {
        scrollOffset = targetScrollOffset;
      }

      const parallaxY = reduceMotion ? 0 : (scrollOffset * 0.22) % (ROW_STEP * 2);
      const scrollWaveY = reduceMotion ? -9999 : (scrollOffset * 0.6) % (height + 160);

      ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
      ctx.clearRect(0, 0, width, height);

      for (let i = 0; i < cells.length; i++) {
        const cell = cells[i];
        const drawY = cell.cy - parallaxY;

        if (drawY < -HEX_RADIUS * 2 || drawY > height + HEX_RADIUS * 2) {
          continue;
        }

        // Compute target energy from fine pointer proximity + scroll wave
        let target = 0;
        if (!reduceMotion && finePointer && pointerActive) {
          const dx = cell.cx - pointerX;
          const dy = drawY - pointerY;
          const dist = Math.hypot(dx, dy);
          if (dist < INFLUENCE_RADIUS) {
            const t = 1 - dist / INFLUENCE_RADIUS;
            // Strong ease-out falloff so center cells snap crisply to black
            target = Math.max(target, 1 - Math.pow(1 - t, 2.2));
          }
        }

        if (!reduceMotion && Math.abs(scrollDiff) > 0.8) {
          const bandDist = Math.abs(drawY - scrollWaveY);
          if (bandDist < 90) {
            const bandStrength = (1 - bandDist / 90) * Math.min(1, Math.abs(scrollDiff) / 28);
            target = Math.max(target, bandStrength * 0.85);
          }
        }

        cell.target = target;

        // Asymmetric easing: snappy enter (0.26), smooth trailing exit (0.09)
        const rate = cell.target > cell.energy ? 0.26 : 0.09;
        cell.energy += (cell.target - cell.energy) * rate;

        if (cell.energy < 0.004 && cell.target === 0) {
          cell.energy = 0;
        } else {
          needsAnotherFrame = true;
        }

        ctx.save();
        ctx.translate(cell.cx, drawY);

        if (cell.energy > 0.004) {
          // Rotate 60deg (π/3) and slightly inset as it flips to solid black
          const rotation = cell.energy * (Math.PI / 3);
          const scale = 1 - cell.energy * 0.08;
          ctx.rotate(rotation);
          ctx.scale(scale, scale);

          drawHexPath(ctx, HEX_RADIUS - 1);
          ctx.fillStyle = `rgba(0, 0, 0, ${(cell.energy * 0.96).toFixed(3)})`;
          ctx.fill();

          ctx.lineWidth = 1.6;
          ctx.strokeStyle = cell.energy > 0.5 ? '#B6EA36' : 'rgba(0, 0, 0, 0.45)';
          ctx.stroke();
        } else {
          drawHexPath(ctx, HEX_RADIUS);
          ctx.lineWidth = 1.15;
          ctx.strokeStyle = 'rgba(0, 0, 0, 0.16)';
          ctx.stroke();
        }

        ctx.restore();
      }

      if (needsAnotherFrame) {
        rafId = window.requestAnimationFrame(renderFrame);
      }
    };

    const scheduleFrame = () => {
      if (rafId === null) {
        rafId = window.requestAnimationFrame(renderFrame);
      }
    };

    const handlePointerMove = (e: PointerEvent) => {
      if (reduceMotion || !finePointer) return;
      const rect = container.getBoundingClientRect();
      pointerX = e.clientX - rect.left;
      pointerY = e.clientY - rect.top;
      pointerActive = true;
      scheduleFrame();
    };

    const handlePointerLeave = () => {
      pointerActive = false;
      pointerX = -9999;
      pointerY = -9999;
      scheduleFrame();
    };

    const handleScroll = () => {
      targetScrollOffset = window.scrollY;
      scheduleFrame();
    };

    const resizeObserver = new ResizeObserver(() => {
      buildGrid();
      scheduleFrame();
    });

    buildGrid();
    scheduleFrame();

    resizeObserver.observe(container);
    container.addEventListener('pointermove', handlePointerMove, { passive: true });
    container.addEventListener('pointerleave', handlePointerLeave, { passive: true });
    window.addEventListener('scroll', handleScroll, { passive: true });

    return () => {
      if (rafId !== null) window.cancelAnimationFrame(rafId);
      resizeObserver.disconnect();
      container.removeEventListener('pointermove', handlePointerMove);
      container.removeEventListener('pointerleave', handlePointerLeave);
      window.removeEventListener('scroll', handleScroll);
    };
  }, [containerRef]);

  return (
    <canvas
      ref={canvasRef}
      aria-hidden="true"
      className="pointer-events-none absolute inset-0 z-0"
    />
  );
}
