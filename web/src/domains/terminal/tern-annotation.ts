type Point = { x: number; y: number };
export type Mark = {
  tool:
    | "pen"
    | "highlight"
    | "arrow"
    | "box"
    | "ellipse"
    | "number"
    | "text"
    | "crop"
    | "redact";
  start: Point;
  end: Point;
  points: Point[];
  text: string;
};

export function rectangle({ start, end }: Pick<Mark, "start" | "end">) {
  return {
    x: Math.min(start.x, end.x),
    y: Math.min(start.y, end.y),
    w: Math.abs(start.x - end.x),
    h: Math.abs(start.y - end.y),
  };
}

export function imagePoint(
  event: Pick<PointerEvent, "clientX" | "clientY">,
  bounds: DOMRect,
  crop: { x: number; y: number; w: number; h: number },
) {
  const x = (event.clientX - bounds.left) / bounds.width;
  const y = (event.clientY - bounds.top) / bounds.height;
  return {
    x: crop.x + Math.round(Math.min(1, Math.max(0, x)) * crop.w),
    y: crop.y + Math.round(Math.min(1, Math.max(0, y)) * crop.h),
  };
}

export function paintMark(
  ctx: CanvasRenderingContext2D,
  mark: Mark,
  ink: string,
  paper: string,
  width: number,
) {
  const { start: a, end: b, tool } = mark;
  const { x, y, w, h } = rectangle(mark);
  ctx.save();
  ctx.strokeStyle = ctx.fillStyle = ink;
  ctx.lineWidth = width;
  ctx.lineCap = ctx.lineJoin = "round";
  ctx.beginPath();
  switch (tool) {
    case "crop":
      ctx.setLineDash([width * 3, width]);
      ctx.strokeRect(x, y, w, h);
      break;
    case "redact":
      // Opaque, integer-aligned coverage: no source pixels in the exported area.
      ctx.fillStyle = "black";
      ctx.fillRect(x, y, w, h);
      break;
    case "ellipse":
      ctx.ellipse(x + w / 2, y + h / 2, w / 2, h / 2, 0, 0, Math.PI * 2);
      ctx.stroke();
      break;
    case "box":
      ctx.strokeRect(x, y, w, h);
      break;
    case "arrow": {
      ctx.moveTo(a.x, a.y);
      ctx.lineTo(b.x, b.y);
      const angle = Math.atan2(b.y - a.y, b.x - a.x);
      const head = Math.min(5 * width, Math.hypot(b.y - a.y, b.x - a.x) * 0.5);
      for (const side of [-0.55, 0.55]) {
        ctx.moveTo(b.x, b.y);
        ctx.lineTo(
          b.x - head * Math.cos(angle + side),
          b.y - head * Math.sin(angle + side),
        );
      }
      ctx.stroke();
      break;
    }
    case "number":
    case "text":
      if (tool === "number") {
        ctx.arc(b.x, b.y, width * 4, 0, Math.PI * 2);
        ctx.fill();
        ctx.fillStyle = paper;
        ctx.textAlign = "center";
      }
      ctx.textBaseline = "middle";
      ctx.font = `bold ${width * 5}px sans-serif`;
      ctx.fillText(mark.text, b.x, b.y);
      break;
    case "highlight":
    case "pen":
      if (tool === "highlight") {
        ctx.globalAlpha = 0.38;
        ctx.lineWidth *= 5;
      }
      if (a.x === b.x && a.y === b.y && mark.points.length <= 1) {
        ctx.arc(a.x, a.y, ctx.lineWidth / 2, 0, Math.PI * 2);
        ctx.fill();
      } else {
        ctx.moveTo(a.x, a.y);
        for (const point of mark.points) ctx.lineTo(point.x, point.y);
        ctx.lineTo(b.x, b.y);
        ctx.stroke();
      }
      break;
  }
  ctx.restore();
}
