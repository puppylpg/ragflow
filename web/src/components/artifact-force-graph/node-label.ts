/*
 *  Copyright 2026 The InfiniFlow Authors. All Rights Reserved.
 *
 *  Licensed under the Apache License, Version 2.0 (the "License");
 *  you may not use this file except in compliance with the License.
 *  You may obtain a copy of the License at
 *
 *      http://www.apache.org/licenses/LICENSE-2.0
 *
 *  Unless required by applicable law or agreed to in writing, software
 *  distributed under the License is distributed on an "AS IS" BASIS,
 *  WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 *  See the License for the specific language governing permissions and
 *  limitations under the License.
 */

import type { NodeObject } from 'react-force-graph-2d';
import {
  getDrawnNodeRadius,
  MinNodeRadius,
  NodeLabelFontSize,
  NodeLabelGap,
} from './node-style';
import { type ArtifactGraphNode } from './types';

export type LabelBounds = { x: number; y: number; halfWidth: number };

export const renderNodeLabel = (
  node: NodeObject,
  ctx: CanvasRenderingContext2D,
  scale: number,
  minLabelPixels = 0,
  occupied?: LabelBounds[],
) => {
  const graphNode = node as ArtifactGraphNode;
  const label = graphNode.name;
  const radius = getDrawnNodeRadius(graphNode.__radius ?? MinNodeRadius);
  const fontSize = Math.max(NodeLabelFontSize, minLabelPixels / scale);
  ctx.font = `${fontSize}px Sans-Serif`;
  if (
    occupied &&
    typeof graphNode.x === 'number' &&
    typeof graphNode.y === 'number'
  ) {
    const x = graphNode.x;
    const y = graphNode.y + radius + NodeLabelGap;
    const halfWidth = ctx.measureText(label).width / 2 + 1;
    if (
      occupied.some(
        (b) =>
          Math.abs(y - b.y) < fontSize + 1 &&
          Math.abs(x - b.x) < b.halfWidth + halfWidth,
      )
    )
      return;
    occupied.push({ x, y, halfWidth });
  }
  ctx.textAlign = 'center';
  ctx.textBaseline = 'top';

  const rootStyle = getComputedStyle(document.documentElement);
  // Primary text keeps the label readable on the canvas; a canvas-colored
  // outline separates it from links passing underneath.
  ctx.fillStyle = `rgb(${rootStyle.getPropertyValue('--text-primary').trim()})`;
  ctx.lineWidth = fontSize / 4;
  ctx.lineJoin = 'round';
  ctx.strokeStyle = `rgb(${rootStyle.getPropertyValue('--bg-canvas').trim()})`;

  if (typeof graphNode.x === 'number' && typeof graphNode.y === 'number') {
    // Below the drawn circle, so the label never overlaps the node fill.
    const labelY = graphNode.y + radius + NodeLabelGap;
    ctx.strokeText(label, graphNode.x, labelY);
    ctx.fillText(label, graphNode.x, labelY);
  }
};
