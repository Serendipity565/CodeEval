
import java.util.*;
import java.io.*;

public class Main {

	static FastReader in = new FastReader();
	static final Random random = new Random();
	static long mod = 1000000007L;
	static HashMap<String, Integer> map = new HashMap<>();

	public static void main(String args[]) throws IOException {
		BufferedReader tt = new BufferedReader(new InputStreamReader(System.in));
		int t = in.nextInt();
		StringBuilder res = new StringBuilder();
		int cse = 1;
		while (t-- > 0) {
			String s = in.nextLine();
			Map<Character,Integer> m = new HashMap<>();
			for(int i = 0;i<s.length();i++) {
				char c = s.charAt(i);
				m.put(c,m.getOrDefault(c, 0)+1);
			}
			long sum = 0;
			for(Map.Entry<Character,Integer> mp: m.entrySet()) {
				if(mp.getValue()<=2) {
					sum+=mp.getValue();
				}
				else sum+=2;
			}
			sum = sum/2;
			res.append("" +sum+"\n");
		}
		print(res);

	}

	static int max(int a, int b) {
		if (a < b)
			return b;
		return a;
	}

	static void ruffleSort(int[] a) {
		int n = a.length;
		for (int i = 0; i < n; i++) {
			int oi = random.nextInt(n), temp = a[oi];
			a[oi] = a[i];
			a[i] = temp;
		}
		Arrays.sort(a);
	}

	static <E> void print(E res) {
		System.out.println(res);
	}

	static int gcd(int a, int b) {
		if (b == 0) {
			return a;
		}
		return gcd(b, a % b);
	}

	static int lcm(int a, int b) {
		return (a / gcd(a, b)) * b;
	}

	static int abs(int a) {
		if (a < 0)
			return -1 * a;
		return a;
	}

	static class FastReader {
		BufferedReader br;
		StringTokenizer st;

		public FastReader() {
			br = new BufferedReader(new InputStreamReader(System.in));
		}

		String next() {
			while (st == null || !st.hasMoreElements()) {
				try {
					st = new StringTokenizer(br.readLine());
				} catch (IOException e) {
					e.printStackTrace();
				}
			}
			return st.nextToken();
		}

		int nextInt() {
			return Integer.parseInt(next());
		}

		long nextLong() {
			return Long.parseLong(next());
		}

		double nextDouble() {
			return Double.parseDouble(next());
		}

		String nextLine() {
			String str = "";
			try {
				str = br.readLine();
			} catch (Exception e) {
				e.printStackTrace();
			}
			return str;
		}

		int[] readintarray(int n) {
			int res[] = new int[n];
			for (int i = 0; i < n; i++)
				res[i] = nextInt();
			return res;
		}

		long[] readlongarray(int n) {
			long res[] = new long[n];
			for (int i = 0; i < n; i++)
				res[i] = nextLong();
			return res;
		}
	}

}
