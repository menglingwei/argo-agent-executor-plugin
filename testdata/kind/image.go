// Copyright 2027 Menglingwei and contributors
// SPDX-License-Identifier: Apache-2.0

// Produce a small, self-contained visual input for the live Workflow.
package main

import (
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
)

func main() {
	img := image.NewRGBA(image.Rect(0, 0, 384, 192))
	for i, c := range []color.RGBA{{0, 0, 255, 255}, {255, 255, 0, 255}, {255, 0, 0, 255}} {
		draw.Draw(img, image.Rect(i*128, 0, (i+1)*128, 192), image.NewUniform(c), image.Point{}, draw.Src)
	}
	fmt.Print("data:image/png;base64,")
	out := base64.NewEncoder(base64.StdEncoding, os.Stdout)
	if err := png.Encode(out, img); err != nil {
		panic(err)
	}
	if err := out.Close(); err != nil {
		panic(err)
	}
}
