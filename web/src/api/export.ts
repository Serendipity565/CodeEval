import { ApiError } from "./client";

const API_BASE_URL = import.meta.env.VITE_API_BASE_URL ?? "/api/v1";

export type GradeExportFormat = "xlsx" | "csv";

function parseDownloadFilename(header: string | null, fallback: string): string {
  if (!header) return fallback;
  const utf8Match = header.match(/filename\*\s*=\s*UTF-8''([^;]+)/i);
  if (utf8Match?.[1]) {
    try {
      return decodeURIComponent(utf8Match[1].trim());
    } catch {
      // Fall back to plain filename below.
    }
  }
  const plainMatch = header.match(/filename\s*=\s*"?([^";]+)"?/i);
  if (plainMatch?.[1]) {
    return plainMatch[1].trim();
  }
  return fallback;
}

async function downloadGradeExport(
  path: string,
  token: string,
  fallbackName: string,
): Promise<void> {
  const response = await fetch(`${API_BASE_URL}${path}`, {
    method: "GET",
    headers: token ? { Authorization: `Bearer ${token}` } : undefined,
  });
  if (!response.ok) {
    const data = await response.json().catch(() => ({}));
    throw new ApiError(data.error ?? "导出报表失败", response.status);
  }
  const blob = await response.blob();
  const filename = parseDownloadFilename(
    response.headers.get("Content-Disposition"),
    fallbackName,
  );
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement("a");
  anchor.href = url;
  anchor.download = filename;
  document.body.appendChild(anchor);
  anchor.click();
  anchor.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export function exportAssignmentGrades(
  assignmentId: string,
  format: GradeExportFormat,
  token: string,
  title: string,
): Promise<void> {
  const safe = title.trim() || `assignment-${assignmentId}`;
  return downloadGradeExport(
    `/assignments/${encodeURIComponent(assignmentId)}/export?format=${format}`,
    token,
    `${safe}_成绩与反馈报表.${format}`,
  );
}

export function exportCourseGrades(
  courseId: string,
  format: GradeExportFormat,
  token: string,
  title: string,
): Promise<void> {
  const safe = title.trim() || `course-${courseId}`;
  return downloadGradeExport(
    `/courses/${encodeURIComponent(courseId)}/export?format=${format}`,
    token,
    `${safe}_课程成绩汇总.${format}`,
  );
}
