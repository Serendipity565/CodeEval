
import javax.print.attribute.IntegerSyntax;
import java.io.BufferedReader;
import java.io.IOException;
import java.io.InputStreamReader;
import java.lang.reflect.Array;
import java.util.Arrays;
import java.util.Scanner;
import java.util.StringTokenizer;
import java.util.*;
import java.lang.Math;

public class Main {
    static class FastReader {
        BufferedReader br;
        StringTokenizer st;

        public FastReader()
        {
            br = new BufferedReader(
                    new InputStreamReader(System.in));
        }

        String next()
        {
            while (st == null || !st.hasMoreElements()) {
                try {
                    st = new StringTokenizer(br.readLine());
                }
                catch (IOException e) {
                    e.printStackTrace();
                }
            }
            return st.nextToken();
        }

        int nextInt() { return Integer.parseInt(next()); }

        long nextLong() { return Long.parseLong(next()); }

        double nextDouble()
        {
            return Double.parseDouble(next());
        }

        String nextLine()
        {
            String str = "";
            try {
                str = br.readLine();
            }
            catch (IOException e) {
                e.printStackTrace();
            }
            return str;
        }
    }
    static long Min(Set<Long> set,long max){
        long x=0;
        for(long i=0;i<=max+1;i++){
            if(!set.contains(i)){
                x= i;
                break;
            }
        }
        return x;

    }

    static int cuberoot(int number)
    {
        // Lower bound
        int left = 1;
        // Upper bound
        int right = number;

        int ans = 0;
        while (left <= right) {
            // Finding the mid value

            int mid = left + (right - left) / 2;
            // Checking the mid value
            if (mid * mid * mid == number) {
                return mid;
            }

            // Shift the lower bound
            if (mid * mid * mid < number) {
                left = mid + 1;
                ans = mid;
            }
            // Shift the upper bound
            else {
                right = mid - 1;
            }
        }
        // Return the ans
        return ans;
    }





    public static void main(String[] args)
    {
        FastReader sc = new FastReader();

        int T = sc.nextInt();
        while(T>0){
          String s = sc.nextLine();
          char c[] = s.toCharArray();
          Set<Character> R = new HashSet<>();
            Set<Character> G = new HashSet<>();

            int i=0;
            int n = s.length();
            int r = 0;
            while(i<n){
                if(!R.contains(c[i])){
                    r++;
                    R.add(c[i]);
                    i++;
                }

                if(i<n && R.contains(c[i])&& G.contains(c[i])){
                    i++;
                }
                if(i<n && !G.contains(c[i])){
                    G.add(c[i]);
                    i++;
                }
                if(i<n && R.contains(c[i])&& G.contains(c[i])){
                    i++;
                }
            }

            if(r>n/2){
                r = r-1;
            }

            System.out.println(r);
            T--;
        }
        }



    }


