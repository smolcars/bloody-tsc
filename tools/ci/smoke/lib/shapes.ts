export interface Shape { readonly name: string; area(): number }

export class Circle implements Shape {
    readonly name = "circle";
    constructor(private radius: number) {}
    area() { return Math.PI * this.radius ** 2 }
}

export type Named<T> = { [K in keyof T as `get${Capitalize<string & K>}`]: () => T[K] };

export enum Size { Small = 1, Large = Small << 4 }
