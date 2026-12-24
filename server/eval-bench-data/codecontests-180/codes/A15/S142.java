import java.io.*;
import java.util.StringTokenizer;

public class Main {
	
	static BufferedReader br = new BufferedReader(new InputStreamReader(System.in));
	static PrintWriter pw = new PrintWriter(System.out);
	
	public static void main(String[] args) throws IOException {
		StringTokenizer st;
		short t = Short.parseShort(br.readLine());
		byte n, ones, zeros;
		
		for (short i=0; i<t; i++) {
			ones = 0; zeros = 0;
			n = Byte.parseByte(br.readLine());
			st = new StringTokenizer(br.readLine());
			for (byte ii=0; ii<n; ii++) {
				int number = Integer.parseInt(st.nextToken());
				if (number == 1) {
					ones++;
				} else if (number == 0) {
					zeros++;
				}
			}
			
			pw.println((long)(Math.pow(2, zeros) * ones));
		}
		
		pw.close();
	}
}
