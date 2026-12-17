import { apiRequest } from "./client";
import type { CalibrationMemory } from "../types";

export const listCalibrationMemories = (token: string, assignmentId: string) =>
  apiRequest<{ memories: CalibrationMemory[] }>(
    `/assignments/${encodeURIComponent(assignmentId)}/calibration`,
    token,
  );

export const reflectCalibrationMemory = (
  token: string,
  assignmentId: string,
  submissionId: string,
) =>
  apiRequest<{ evolved: boolean; memory?: CalibrationMemory }>(
    `/assignments/${encodeURIComponent(assignmentId)}/calibration/reflect`,
    token,
    { method: "POST", body: JSON.stringify({ submissionId }) },
  );

export const activateCalibrationMemory = (
  token: string,
  assignmentId: string,
  memoryId: string,
) =>
  apiRequest<{ memory: CalibrationMemory }>(
    `/assignments/${encodeURIComponent(assignmentId)}/calibration/${encodeURIComponent(memoryId)}/activate`,
    token,
    { method: "POST" },
  );

export const archiveCalibrationMemory = (
  token: string,
  assignmentId: string,
  memoryId: string,
) =>
  apiRequest<{ memory: CalibrationMemory }>(
    `/assignments/${encodeURIComponent(assignmentId)}/calibration/${encodeURIComponent(memoryId)}/archive`,
    token,
    { method: "POST" },
  );
