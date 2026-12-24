
import java.io.BufferedReader;
import java.io.IOException;
import java.io.InputStreamReader;
import java.io.PrintWriter;
import java.util.*;

public class Main {
	static PrintWriter out;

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
			} catch (IOException e) {
				e.printStackTrace();
			}
			return str;
		}
	}

	public static void main(String[] args) {

		FastReader s = new FastReader();
		int n = s.nextInt();

		while (n-- > 0) {
			String string = s.nextLine();
			solve(string);
		}
	}

	public static void solve(String s) {
		out = new PrintWriter(System.out);
		int[] counts = new int[26];
        int ans = 0, ones = 0;
 
        for (int i = 0; i < s.length(); i++) {
            counts[s.charAt(i) - 'a']++;
        }
 
        for (int i = 0; i < 26; i++) {
            if (counts[i] >= 2) {
                ans++;
            } else if (counts[i] == 1) {
                ones++;
            }
        }
		out.println(ans);
		out.flush();
	}

}