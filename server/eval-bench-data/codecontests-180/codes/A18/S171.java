import java.io.*;
import java.util.*;

public class Main {
    public static void main(String[] args) throws IOException{
        //BufferedReader f = new BufferedReader(new FileReader("uva.in"));
        BufferedReader f = new BufferedReader(new InputStreamReader(System.in));
        PrintWriter out = new PrintWriter(new BufferedWriter(new OutputStreamWriter(System.out)));
        int t = Integer.parseInt(f.readLine());
        while(t-- > 0) {
            StringTokenizer st = new StringTokenizer(f.readLine());
            int n = Integer.parseInt(st.nextToken());
            int m = Integer.parseInt(st.nextToken());
            st = new StringTokenizer(f.readLine());
            int[] a = new int[m];
            for(int i = 0; i < m; i++) {
                a[i] = Integer.parseInt(st.nextToken());
            }
            int ans = 0;
            for(int i = 0; i < m; i++) {
                for(int j = 0; j < i; j++) {
                    if(a[i] > a[j]) {
                        ans++;
                    }
                }
            }
            out.println(ans);
        }
        f.close();
        out.close();
    }
}