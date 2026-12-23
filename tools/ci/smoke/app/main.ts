import { Circle, Size, type Named, type Shape } from "../lib/shapes";

const shapes: Shape[] = [new Circle(2)];
const names: Named<{ size: Size }> = { getSize: () => Size.Large };

export async function* walk(limit: bigint) {
    for (const s of shapes) yield `${s.name}: ${s.area().toFixed(2)} of ${limit}`;
}

// Two mistakes, so that the errors are tested too.
const wrong: number = names.getSize;
shapes[0].name = "square";
