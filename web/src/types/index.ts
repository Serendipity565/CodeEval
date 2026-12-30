export type Rubric = {
  key: string;
  name: string;
  description: string;
  weight: number;
};
export type TestCase = {
  name: string;
  input: string;
  expected: string;
  hidden: boolean;
  weight: number;
  timeoutMs: number;
};
export type Course = {
  id: string;
  teacherId: string;
  teacherName: string;
  title: string;
  description: string;
  studentCount: number;
  assignmentCount: number;
  enrolled: boolean;
};
export type CourseStudent = {
  id: string;
  name: string;
  username: string;
  enrolledAt: string;
};
export type AssignmentStudent = {
  id: string;
  name: string;
  username: string;
  submissionCount: number;
  submissionId?: string;
  submittedAt?: string;
  submissionStatus?: Submission["status"];
  score?: number;
  maxScore?: number;
  hasEvaluation?: boolean;
};
export type ScoreBucket = {
  key: string;
  label: string;
  count: number;
  ratio: number;
};
export type DimensionStat = {
  key: string;
  name: string;
  maxScore: number;
  count: number;
  mean: number;
  rate: number;
  stdDev: number;
  variance: number;
};
export type CommonIssueStat = {
  category: string;
  label: string;
  count: number;
  ratio: number;
  sample?: string;
};
export type ComplexitySummary = {
  analyzedCount: number;
  meanCyclomatic: number;
  maxCyclomatic: number;
  meanNesting: number;
  warningSubmissions: number;
};
export type AssignmentAnalytics = {
  assignmentId: string;
  title: string;
  language: string;
  expectedStudents: number;
  submittedStudents: number;
  submissionRate: number | null;
  gradedCount: number;
  needsReviewCount: number;
  failedCount: number;
  mean: number | null;
  stdDev: number | null;
  variance: number | null;
  minScore: number | null;
  maxScore: number | null;
  passRate: number | null;
  excellentRate: number | null;
  buckets: ScoreBucket[];
  dimensions: DimensionStat[];
  commonIssues: CommonIssueStat[];
  complexity?: ComplexitySummary;
};
export type CourseAssignmentTrend = {
  assignmentId: string;
  title: string;
  language: string;
  dueAt: string;
  expectedStudents: number;
  submittedStudents: number;
  submissionRate: number | null;
  gradedCount: number;
  needsReviewCount: number;
  mean: number | null;
  stdDev: number | null;
  variance: number | null;
  minScore: number | null;
  maxScore: number | null;
  passRate: number | null;
  dimensions: DimensionStat[];
};
export type CourseDimensionSummary = {
  key: string;
  name: string;
  assignmentCount: number;
  sampleCount: number;
  meanRate: number;
  stdDevRate: number;
};
export type CourseAnalytics = {
  courseId: string;
  courseTitle: string;
  studentCount: number;
  assignmentCount: number;
  gradedAssignmentCount: number;
  averageSubmissionRate: number | null;
  overallMean: number | null;
  overallStdDev: number | null;
  overallVariance: number | null;
  assignments: CourseAssignmentTrend[];
  dimensions: CourseDimensionSummary[];
};
export type Assignment = {
  courseId: string;
  courseTitle: string;
  expectedStudents: number;
  submittedStudents: number;
  submissionRate: number | null;
  id: string;
  teacherId: string;
  teacherName: string;
  title: string;
  language: string;
  description: string;
  status: "open" | "closed";
  maxSubmissions: number;
  dueAt: string;
  rubric: Rubric[];
  llmEvaluationEnabled: boolean;
  hasReferenceMaterial: boolean;
  testCases: TestCase[];
  hasHiddenTests: boolean;
  referenceSolution?: string;
  starterCode?: string;
  knowledgeBase?: string;
};
export type StaticFunctionMetric = {
  name: string;
  startLine: number;
  endLine: number;
  lineCount: number;
  cyclomatic: number;
  maxNesting: number;
};
export type StaticEvidence = {
  language: string;
  analyzer?: string;
  totalLines: number;
  nonEmptyLines: number;
  codeLines: number;
  commentLines: number;
  commentRatio: number;
  maxLineLength: number;
  branchCount: number;
  loopCount: number;
  functionHints: number;
  functionCount: number;
  cyclomaticHint: number;
  cyclomaticComplexity: number;
  maxNestingDepth: number;
  maxFunctionLines: number;
  functions?: StaticFunctionMetric[];
  syntaxChecked: boolean;
  syntaxValid: boolean;
  syntaxErrors: string[];
  compilerWarnings?: string[];
  warnings: string[];
  limitations: string[];
};
export type IssueResolution = {
  issue: string;
  status: "resolved" | "partially_resolved" | "unresolved";
  evidence: string;
};
export type Evaluation = {
  incomplete?: boolean;
  durationMs?: number;
  total: number;
  maxTotal: number;
  summary: string;
  provider: string;
  strengths?: string[];
  issues?: string[];
  improvements?: string[];
  confidence: number;
  verified: boolean;
  evidenceType: string;
  promptVersion: string;
  evaluatorVersion: string;
  calibrationVersion?: number;
  modelCalls: number;
  contextSources?: string[];
  execution?: {
    language: string;
    compileOk: boolean;
    compileError?: string;
    passed: number;
    total: number;
    passedWeight: number;
    totalWeight: number;
    results: {
      name: string;
      passed: boolean;
      hidden: boolean;
      input?: string;
      expected?: string;
      actual?: string;
      exitCode: number;
      durationMs: number;
      error?: string;
    }[];
  };
  analysis?: {
    category: string;
    severity: string;
    location: string;
    evidence: string;
    explanation: string;
  }[];
  issueResolutions?: IssueResolution[];
  static?: StaticEvidence;
  dimensions: {
    unscored?: boolean;
    key: string;
    name: string;
    criterion?: string;
    score: number;
    maxScore: number;
    evidence: string;
    suggestion: string;
    confidence: number;
    verified: boolean;
    evidenceType: string;
  }[];
};
export type Submission = {
  id: string;
  assignmentId: string;
  studentId: string;
  studentName: string;
  submittedAt: string;
  status: "queued" | "evaluating" | "graded" | "needs_review" | "failed";
  progress: number;
  code: string;
  evaluation?: Evaluation;
  review?: Review;
};
export type AssessmentDimension = {
  key: string;
  name: string;
  score: number;
  maxScore: number;
};
export type Review = {
  id: string;
  reviewerName: string;
  comment: string;
  dimensions: AssessmentDimension[];
  total: number;
  maxTotal: number;
  createdAt: string;
};
export type Assessment = { reviews: Review[] };
export type CalibrationRule = {
  id: string;
  dimensionKey: string;
  triggerPattern: string;
  calibrationRule: string;
  biasType: string;
  status: "active" | "deprecated";
  supportCount: number;
  sourceReviewIds?: string[];
};
export type AnalysisFocusItem = {
  id: string;
  category: string;
  checkItem: string;
  status: "active" | "deprecated";
  supportCount: number;
  sourceReviewIds?: string[];
};
export type CalibrationExemplar = {
  id: string;
  codeSummary: string;
  executionSummary?: string;
  scores: AssessmentDimension[];
  rationale: string;
  status: "active" | "deprecated";
  sourceReviewId?: string;
};
export type CalibrationMemory = {
  id: string;
  assignmentId: string;
  version: number;
  status: "candidate" | "active" | "archived";
  sourceReviewId?: string;
  sourceSubmissionId?: string;
  scoreDelta: number;
  summary: string;
  rules: CalibrationRule[];
  analysisFocus: AnalysisFocusItem[];
  exemplars: CalibrationExemplar[];
  createdAt: string;
  activatedAt?: string;
  activatedBy?: string;
};
export type User = {
  id: number;
  username: string;
  displayName: string;
  role: "teacher" | "student";
};
export type AuthState = { token: string; user: User };
export type View =
  | "courses"
  | "home"
  | "assignments"
  | "submissions"
  | "publish"
  | "edit"
  | "similarity";

export type SimilarityRange = { startLine: number; endLine: number };
export type AIEvidence = {
  citationId?: string;
  matchId?: string;
  startLine: number;
  endLine: number;
  quote: string;
  explanation: string;
  counted?: boolean;
  sourceId?: string;
  sourceCitationId?: string;
  sourceStartLine?: number;
  sourceEndLine?: number;
  sourceQuote?: string;
};
export type AISampleLibrary = {
  status: "missing" | "partial" | "ready";
  expectedCount: number;
  bank: {
    fingerprint: string;
    generatedAt: string;
    samples: { id: string; approach: string; code: string }[];
  } | null;
};
export type AIDimension = {
  evidenceBasis?: "sample_comparison";
  key: "task_fit" | "structure" | "comments" | "sample_match" | "history";
  label: string;
  weight: number;
  effectiveWeight?: number;
  status: "assessed" | "insufficient_evidence";
  score: number | null;
  effectiveScore: number | null;
  strength: "none" | "weak" | "moderate" | "strong";
  reason: string;
  alternative?: string;
  evidence: AIEvidence[];
  included: boolean;
  exclusionReason?: string;
};
export type AIDetection = {

  localDetection?: {
    device?: string;
    deviceName?: string;
    precision?: string;
    encoderRepo?: string;
    temperature?: number;
    calibrationApplied?: boolean;
    version: string;
    language: string;
    aiScore: number | null;
    totalTokens: number;
    coveredTokens: number;
    truncated: boolean;
    maxSequenceTokens: number;
    overlapTokens: number;
    encoderRevision: string;
    checkpointRevision: string;
    preprocessingVersion: string;
    chunks: {
      index: number;
      startLine: number;
      endLine: number;
      tokenCount: number;
      weightTokens: number;
      aiScore: number;
    }[];
  };
  submissionId: string;
  status: "estimated" | "insufficient_evidence";
  aiRate: number | null;
  confidence: number;
  summary: string;
  evidence: AIEvidence[];
  limitations: string[];
  checks?: string[];
  execution?: Evaluation["execution"];
  model: string;
  modelCalls: number;
  generatedAt: string;
  promptVersion?: string;
  scoringVersion?: string;
  citationVersion?: string;
  recalculatedFromVersion?: string;
  dimensions?: AIDimension[];
  coverage?: number;
  aggregationNotes?: string[];
  sampleComparison?: {
    status: "unavailable" | "compared";
    fingerprint?: string;
    generatedAt?: string;
    samples: {
      id: string;
      approach: string;
      code?: string;
      pair: SimilarityPair;
    }[];
    note: string;
  };
};
export type SimilarityMatch = {
  a: SimilarityRange;
  b: SimilarityRange;
  tokens: number;
  kind: "exact" | "renamed";
};
export type SimilaritySource = {
  id: string;
  studentId: string;
  studentName: string;
  submittedAt: string;
  code: string;
  tokenCount: number;
  excludedTokens: number;
};
export type SimilarityPair = {
  a: string;
  b: string;
  similarity: number;
  coverageA: number;
  coverageB: number;
  matchedTokens: number;
  matches: SimilarityMatch[];
};
export type SimilarityReport = {
  assignmentId: string;
  language: string;
  selection: "latest_per_student" | "selected_pair";
  generatedAt: string;
  version: string;
  minTokens: number;
  template: string;
  comparedPairs: number;
  sources: SimilaritySource[];
  pairs: SimilarityPair[];
};
