import argparse
import json
import pathlib

import numpy
from PIL import Image

PATCH_SIZE = 96
SATURATIONS = [0.0, 0.5, 1.0]

PATCHES = {
    "skin": [224, 172, 140],
    "sky": [120, 170, 230],
    "grass": [80, 150, 60],
    "sunset": [240, 120, 60],
    "navy": [30, 40, 90],
    "grey-25": [64, 64, 64],
    "grey-50": [128, 128, 128],
    "grey-75": [191, 191, 191],
    "brick": [160, 70, 50],
    "purple": [130, 80, 170],
    "teal": [40, 150, 150],
    "lemon": [240, 230, 100],
    "brown": [110, 80, 50],
    "pink": [240, 160, 200],
}

SPECTRA = {
    "inks": ["black", "white", "yellow", "red", "blue", "green"],
    "desaturated": [[0, 0, 0], [255, 255, 255], [255, 255, 0], [255, 0, 0], [0, 0, 255], [0, 255, 0]],
    "saturated": [[0, 0, 0], [161, 164, 165], [208, 190, 71], [156, 72, 75], [61, 59, 94], [58, 91, 70]],
    "clean": False,
}

SEVEN_DESATURATED = [[0, 0, 0], [255, 255, 255], [0, 255, 0], [0, 0, 255], [255, 0, 0], [255, 255, 0], [255, 140, 0]]

UC8159 = {
    "inks": ["black", "white", "green", "blue", "red", "yellow", "orange"],
    "desaturated": SEVEN_DESATURATED,
    "saturated": [[57, 48, 57], [255, 255, 255], [58, 91, 70], [61, 59, 94], [156, 72, 75], [208, 190, 71], [177, 106, 73]],
    "clean": True,
}

AC073TC1A = {
    "inks": ["black", "white", "green", "blue", "red", "yellow", "orange"],
    "desaturated": SEVEN_DESATURATED,
    "saturated": [[0, 0, 0], [217, 242, 255], [3, 124, 76], [27, 46, 198], [245, 80, 34], [255, 255, 68], [239, 121, 44]],
    "clean": True,
}

MODELS = {
    "impression-5.7": UC8159,
    "impression-4.0": UC8159,
    "impression-7.3": AC073TC1A,
    "impression-7.3-spectra6": SPECTRA,
    "impression-4.0-spectra6": SPECTRA,
    "impression-13.3-spectra6": SPECTRA,
}


def palette_blend(family, saturation):
    palette = []
    for saturated, desaturated in zip(family["saturated"], family["desaturated"]):
        palette += [int(s * saturation + d * (1.0 - saturation)) for s, d in zip(saturated, desaturated)]
    if family["clean"]:
        palette += [255, 255, 255]
    return palette


def quantize(family, rgb, saturation):
    image = Image.new("RGB", (PATCH_SIZE, PATCH_SIZE), tuple(rgb))
    palette_image = Image.new("P", (1, 1))
    if family["clean"]:
        palette_image.putpalette(palette_blend(family, saturation) + [0, 0, 0] * 248)
        image.load()
        palette_image.load()
        indices = numpy.array(image._new(image.im.convert("P", True, palette_image.im)), dtype=numpy.uint8)
        indices[indices == 7] = 1
    else:
        palette_image.putpalette(palette_blend(family, saturation))
        indices = numpy.array(image.quantize(len(family["inks"]), palette=palette_image, dither=Image.Dither.FLOYDSTEINBERG))
    counts = numpy.bincount(indices.ravel(), minlength=len(family["inks"]))
    return {ink: round(float(count) / indices.size, 4) for ink, count in zip(family["inks"], counts) if count}


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("output", type=pathlib.Path)
    args = parser.parse_args()
    mixes = {}
    for model, family in MODELS.items():
        for saturation in SATURATIONS:
            for name, rgb in PATCHES.items():
                mixes.setdefault(model, {}).setdefault(str(saturation), {})[name] = quantize(family, rgb, saturation)
    reference = {"patch_size": PATCH_SIZE, "patches": PATCHES, "mixes": mixes}
    args.output.write_text(json.dumps(reference, indent=1, sort_keys=True) + "\n")


if __name__ == "__main__":
    main()
